package app

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ptyhost"
	"ofam.dev/ochazuke/core"
)

// snapshotErrHost is a Host that tells a session it does not hold (ok false,
// nil error) apart from a read that failed (non-nil error: a timeout, a closed
// socket, a daemon restarting), which says nothing about the session.
type snapshotErrHost interface {
	SnapshotErr(id string) (ptyhost.Frame, bool, error)
}

// paneExitErrProber is paneExitProber with the same distinction.
type paneExitErrProber interface {
	ExitStatusErr(id string) (exited bool, code int, ok bool, err error)
}

// snapshotHost reads one session's screen. A Host without SnapshotErr never
// fails: its answer is taken as it is.
func (a *App) snapshotHost(id string) (ptyhost.Frame, bool, error) {
	if h, ok := a.panes.Host.(snapshotErrHost); ok {
		return h.SnapshotErr(id)
	}
	f, ok := a.panes.Host.Snapshot(id)
	return f, ok, nil
}

// probeExit asks the prober for a session's exit state. known is false when
// the question could not be answered, so nothing may be concluded from it.
func probeExit(p paneExitProber, id string) (exited, held, known bool) {
	if ep, ok := p.(paneExitErrProber); ok {
		exited, _, held, err := ep.ExitStatusErr(id)
		return exited, held, err == nil
	}
	exited, _, held = p.ExitStatus(id)
	return exited, held, true
}

// paneExit is a session that ended: its process exited with code, or (gone)
// the host answered that it no longer holds the session.
type paneExit struct {
	id   string
	code int
	gone bool
}

// pollShownSession re-reads one session's screen and reports whether its
// revision or size changed, and the session when it exited or vanished. A
// read that failed changes nothing: the frame stays and nothing has ended.
func (a *App) pollShownSession(id string) (moved bool, exit paneExit) {
	if id == "" {
		return false, paneExit{}
	}
	old, had := a.rt.live.frames[id]
	f, ok, err := a.snapshotHost(id)
	switch {
	case err != nil:
		return false, paneExit{}
	case !ok:
		delete(a.rt.live.frames, id)
		if had {
			return true, paneExit{id: id, code: paneExitUnknown, gone: true}
		}
		return false, paneExit{}
	case had && sameScreen(old, f):
		return false, paneExit{}
	}
	a.rt.live.frames[id] = f
	if f.Exited && (!had || !old.Exited) {
		exit = paneExit{id: id, code: f.ExitCode}
	}
	a.harvestPolledScreen(id, f)
	return true, exit
}

// sameScreen reports whether two reads of a session draw the same: nothing
// was written, resized or ended between them.
func sameScreen(a, b ptyhost.Frame) bool {
	return a.Revision == b.Revision && a.Cols == b.Cols && a.Rows == b.Rows && a.Exited == b.Exited
}

// harvestPolledScreen harvests context from a screen just read, at the live
// app's harvest pace.
func (a *App) harvestPolledScreen(id string, f ptyhost.Frame) {
	if a.opts.Live && !a.shouldHarvestScreen(id) {
		return
	}
	if pane, err := a.Store.Get(core.Ref{Kind: data.KindPane, ID: id}); err == nil {
		a.harvestScreenLines(*pane, f.Lines, f.Cols, f.Revision)
	}
}

// paneExitProber is the cheap exit probe a Host may offer: whether a session's
// process has exited, without rendering or copying its screen.
type paneExitProber interface {
	ExitStatus(id string) (exited bool, code int, ok bool)
}

// paneWatch is what the background loops know about the tracked sessions, so
// output on a session nobody is looking at does not wake the UI. The UI
// goroutine publishes it; the Host's change feed and the store watcher read it.
type paneWatch struct {
	fed     atomic.Bool                     // the change feed filters wake-ups by visibility
	prober  paneExitProber                  // the Host's exit probe, set before fed
	visible atomic.Pointer[map[string]bool] // sessions on screen
	hidden  atomic.Pointer[map[string]bool] // tracked sessions off screen -> exited when last read

	mu       sync.Mutex
	dirty    map[string]bool // hidden sessions with output not read yet
	dirtyDue time.Time       // when the watcher may next wake the UI to read them
}

// publishShownPanes tells the background loops which sessions are on screen
// and which tracked ones are not. It reports whether a session came on screen:
// its frame may be stale (hidden sessions are not re-read), so the caller wakes
// the UI to read it.
func (a *App) publishShownPanes(visible map[string]bool) (appeared bool) {
	w := &a.rt.live.panes
	if prev := w.visible.Load(); prev == nil || !maps.Equal(*prev, visible) {
		for id := range visible {
			if prev == nil || !(*prev)[id] {
				appeared = true
			}
		}
		w.visible.Store(&visible)
	}
	hidden := make(map[string]bool, len(a.rt.live.frames))
	for id, f := range a.rt.live.frames {
		if !visible[id] {
			hidden[id] = f.Exited
		}
	}
	if prev := w.hidden.Load(); prev == nil || !maps.Equal(*prev, hidden) {
		w.hidden.Store(&hidden)
	}
	w.mu.Lock()
	maps.DeleteFunc(w.dirty, func(id string, _ bool) bool { _, off := hidden[id]; return !off })
	w.mu.Unlock()
	return appeared
}

// syncShownPanes publishes the sessions the view just drew. It runs after
// every View while the change feed filters by visibility.
func (a *App) syncShownPanes(s core.State) {
	if a.rt == nil || a.panes == nil || a.panes.Host == nil || !a.rt.live.panes.fed.Load() {
		return
	}
	if a.publishShownPanes(a.visibleTerminalPanes(s)) {
		a.Notify()
	}
}

// paneChanged is the change feed's question for one session's output: should
// it wake the UI? Only for a session on screen. Output on a hidden session is
// remembered, and the store watcher picks it up at its own slow pace.
func (a *App) paneChanged(id string) bool {
	w := &a.rt.live.panes
	visible, hidden := w.visible.Load(), w.hidden.Load()
	if visible == nil || hidden == nil || (*visible)[id] {
		return true
	}
	if _, tracked := (*hidden)[id]; tracked {
		w.mu.Lock()
		if w.dirty == nil {
			w.dirty = map[string]bool{}
		}
		w.dirty[id] = true
		w.mu.Unlock()
	}
	return false
}

// hiddenPanesNeedWake is the store watcher's look at the sessions off screen:
// one exited or went away, or their unread output is due for a context
// harvest. It is safe from any goroutine and reads no screen.
func (a *App) hiddenPanesNeedWake() bool {
	w := &a.rt.live.panes
	hidden := w.hidden.Load()
	if !w.fed.Load() || hidden == nil || len(*hidden) == 0 {
		return false
	}
	if w.prober == nil {
		return true // no cheap probe: the wake-up reads the sessions itself
	}
	for id, wasExited := range *hidden {
		if exited, held, known := probeExit(w.prober, id); known && (!held || exited != wasExited) {
			return true
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if now := time.Now(); len(w.dirty) > 0 && !now.Before(w.dirtyDue) {
		w.dirtyDue = now.Add(liveScreenHarvestInterval)
		return true
	}
	return false
}

// hiddenPaneNeedsRead reports whether the wake-up must read a hidden session's
// screen: it exited or went away, or it has unread output and its context
// harvest is due. Anything else leaves the screen unread until it is shown.
func (a *App) hiddenPaneNeedsRead(id string) bool {
	w := &a.rt.live.panes
	if w.prober == nil {
		return true
	}
	if exited, held, known := probeExit(w.prober, id); known && (!held || exited != a.rt.live.frames[id].Exited) {
		return true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.dirty[id] || !a.shouldHarvestScreen(id) {
		return false
	}
	delete(w.dirty, id)
	return true
}

// visibleTerminalPanes returns the set of pane IDs whose live terminal screen
// is currently visible in s. Background PTY output on hidden panes must not
// force full-page UI rebuilds while the owner reads a Project Page or Work view.
func (a *App) visibleTerminalPanes(s core.State) map[string]bool {
	vis := map[string]bool{}
	if sm := a.activeScratch(); sm != nil && sm.paneID != "" {
		vis[sm.paneID] = true
	}
	if s.ActivePage == SpacePanes {
		_, _, onProj := a.selectedRailProject()
		if !onProj {
			if a.rt.live.shown != "" {
				vis[a.rt.live.shown] = true
			}
			if a.rt.live.shownSide != "" {
				vis[a.rt.live.shownSide] = true
			}
		} else if cid := a.activeChildPaneID(s); cid != "" && a.projectChildPaneViewEnabled() {
			vis[cid] = true
			if a.rt.live.shownSide != "" {
				vis[a.rt.live.shownSide] = true
			}
		}
	} else if isProjectTab(s.ActivePage) {
		if cid := a.activeChildPaneID(s); cid != "" && a.projectChildPaneViewEnabled() {
			vis[cid] = true
			if a.rt.live.shownSide != "" {
				vis[a.rt.live.shownSide] = true
			}
		}
	}
	return vis
}

// screenMoved re-reads the sessions on screen and reports whether what is
// drawn changed, and which sessions exited. While the Host's change feed
// filters wake-ups, a tracked session off screen is read only when it exited
// or its context harvest is due; otherwise every tracked session is read.
func (a *App) screenMoved(s core.State) (bool, []paneExit) {
	if a.panes.Host == nil {
		return false, nil
	}
	visible := a.visibleTerminalPanes(s)
	fed := a.rt.live.panes.fed.Load()
	ids := slices.Collect(maps.Keys(visible))
	for id := range a.rt.live.frames {
		if !visible[id] && (!fed || a.hiddenPaneNeedsRead(id)) {
			ids = append(ids, id)
		}
	}
	moved := false
	var exited []paneExit
	for _, id := range ids {
		if id == "" {
			continue
		}
		m, exit := a.pollShownSession(id)
		// Background PTY output on hidden panes (e.g. while sitting on a Project Page
		// with no live terminal open) must not force full-page UI rebuilds.
		if m && visible[id] {
			moved = true
		}
		if exit.id != "" {
			moved = true
			exited = append(exited, exit)
		}
	}
	if fed {
		a.publishShownPanes(visible)
	}
	return moved, exited
}
