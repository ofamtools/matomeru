package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ptyhost"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
)

// A pane the daemon reports as exited (runStatus "exited", no pid, absent from
// the daemon) is marked dead and archived at startup, even while other panes
// are live, and nothing is spawned.
func TestStartupReconcileArchivesDaemonExitedPane(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("SHELL", "/bin/sh")
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	_, client := startTestDaemon(t, store)

	a, err := New(store, Options{Live: true, Daemon: client, Watch: time.Hour, FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	enableLegacyPagesForTest(a, SpacePanes)
	d := NewDriver(a, 120, 36)
	live, _, err := store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{
		"title": "live", "harness": "sh", "command": "exec cat", "cwd": t.TempDir(),
	}}, User)
	if err != nil {
		t.Fatal(err)
	}
	wake(d)
	d.Keys("1", "enter", "enter")
	if !a.hasSession(live.ID) {
		t.Fatalf("live pane not attached: %q", a.Status())
	}
	ghost, _, err := store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{
		"title": "ghost", "runStatus": "exited", "cwd": t.TempDir(),
	}}, User)
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	before, _ := client.List(context.Background())

	b, err := New(store, Options{Live: true, Daemon: client, Watch: time.Hour, FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })

	rec, err := store.Get(ghost.Ref())
	if err != nil || !rec.IsArchived() || rec.Text("runStatus") != "dead" {
		t.Fatalf("daemon-exited pane not dead+archived: %+v err=%v", rec, err)
	}
	if lr, _ := store.Get(live.Ref()); lr == nil || lr.IsArchived() {
		t.Fatal("live pane must stay active")
	}
	after, _ := client.List(context.Background())
	if len(after) != len(before) {
		t.Fatalf("reconcile changed daemon panes: %d -> %d", len(before), len(after))
	}
}

// Hook telemetry the daemon still holds for an ended pane is not shown.
func TestHookStateClearedForEndedPane(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	p, _, _ := store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{"title": "p", "runStatus": "running"}}, User)
	a.setTelemetry(&daemon.TelemetryResult{Telemetry: map[string]*daemon.PaneTelemetry{p.ID: {State: daemon.StateRunning}}}, true)
	if st, _, _ := a.effectiveHookState(p.ID); st != daemon.StateRunning {
		t.Fatalf("running pane hook state = %q", st)
	}
	a.markPaneDead(p.ID, 0)
	if st, pt, _ := a.effectiveHookState(p.ID); st != "" || pt != nil {
		t.Fatalf("dead pane still shows hook state %q", st)
	}
}

// Absent from a live daemon, a pane in any state only a live process can be
// in is stale; a shell pane that never reported is not.
func TestPaneStaleInDaemonCoversEveryLiveState(t *testing.T) {
	for st, want := range map[string]bool{
		"running": true, "waiting": true, "idle": true, "done": true, "needs_you": true,
		"dead": true, "exited": true, "unknown": false, "": false,
	} {
		rec := data.Record{Kind: data.KindPane, ID: "p", Fields: map[string]any{"runStatus": st}}
		if got := paneStaleInDaemon(rec, false); got != want {
			t.Errorf("paneStaleInDaemon(runStatus %q) = %v, want %v", st, got, want)
		}
	}
}

// Stopping an archived pane's session marks the pane dead at once.
func TestDropSessionMarksPaneDead(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	host := newWave3FakeHost()
	a.panes.Host = host
	p, _, _ := store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{"title": "p", "runStatus": "idle"}}, User)
	_ = host.Open(p.ID, "cat", "", 80, 24)
	a.rt.live.frames[p.ID], _ = host.Snapshot(p.ID)
	if _, _, err := store.Archive(p.Ref(), User); err != nil {
		t.Fatal(err)
	}
	if !a.reapArchivedSessions() {
		t.Fatal("archived pane's session was not reaped")
	}
	if _, ok := host.Snapshot(p.ID); ok {
		t.Fatal("archived pane's session still open")
	}
	if rec, _ := store.Get(p.Ref()); rec.Text("runStatus") != "dead" {
		t.Fatalf("reaped pane runStatus = %q, want dead", rec.Text("runStatus"))
	}
}

// With a daemon attached, an agent pane counts as live only while the daemon
// holds a running process for it.
func TestLiveAgentPaneNeedsDaemonSession(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("SHELL", "/bin/sh")
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	_, client := startTestDaemon(t, store)
	a, err := New(store, Options{Live: true, Daemon: client, Watch: time.Hour, FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	mk := func(title string) data.Record {
		rec, _, err := store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{
			"title": title, "harness": "claude", "runStatus": "unknown",
		}}, User)
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}
	held, absent := mk("held"), mk("absent")
	if err := client.Open(context.Background(), daemon.OpenRequest{ID: held.ID, Cmd: "exec cat", Cols: 40, Rows: 10}); err != nil {
		t.Fatal(err)
	}
	if !a.isLiveAgentPane(held) {
		t.Fatal("pane with a running daemon session is not live")
	}
	if a.isLiveAgentPane(absent) {
		t.Fatal("pane the daemon does not hold counts as live")
	}
}

// Archiving a pane this client never showed closes its session and marks it
// dead at once, without waiting for the daemon's reconcile.
func TestArchivingUnviewedPaneEndsItsSession(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	host := newWave3FakeHost()
	a.panes.Host = host
	d := NewDriver(a, 120, 36)
	p, _, _ := store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{"title": "p", "runStatus": "idle"}}, User)
	_ = host.Open(p.ID, "cat", "", 80, 24)
	ref := p.Ref()
	d.Send(core.CommandEvent{Command: core.Command{ID: views.CmdArchive, Actor: User, Target: &ref}})
	rec, _ := store.Get(ref)
	if !rec.IsArchived() || rec.Text("runStatus") != "dead" {
		t.Fatalf("archived pane: archived=%v runStatus=%q, want archived and dead", rec.IsArchived(), rec.Text("runStatus"))
	}
	if _, ok := host.Snapshot(p.ID); ok {
		t.Fatal("archived pane's session still open")
	}
}

// flakyHost is a Host whose reads can fail the way a daemon call does (a
// timeout, a closed socket): SnapshotErr then reports an error, which says
// nothing about the session. It records every Close and can observe an Open.
type flakyHost struct {
	*launchCaptureHost
	fail   bool
	closes []string
	onOpen func(id string)
}

func (h *flakyHost) OpenWithEnv(id, cmd, cwd string, cols, rows int, env map[string]string) error {
	if h.onOpen != nil {
		h.onOpen(id)
	}
	return h.launchCaptureHost.OpenWithEnv(id, cmd, cwd, cols, rows, env)
}

func (h *flakyHost) Open(id, cmd, cwd string, cols, rows int) error {
	return h.OpenWithEnv(id, cmd, cwd, cols, rows, nil)
}

func (h *flakyHost) Close(id string) error {
	h.closes = append(h.closes, id)
	return h.launchCaptureHost.Close(id)
}

func (h *flakyHost) Snapshot(id string) (ptyhost.Frame, bool) {
	f, ok, _ := h.SnapshotErr(id)
	return f, ok
}

func (h *flakyHost) SnapshotErr(id string) (ptyhost.Frame, bool, error) {
	if h.fail {
		return ptyhost.Frame{}, false, errors.New("daemon call timed out")
	}
	f, ok := h.launchCaptureHost.Snapshot(id)
	return f, ok, nil
}

// Opening an archived pane again makes it active before its session starts, so
// neither this client's archive reap nor the daemon's reconcile stops it.
func TestReopenArchivedScratchPaneRestoresAndSurvivesReap(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("SHELL", "/bin/sh")
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	srv, client := startTestDaemon(t, store)
	a, err := New(store, Options{Live: true, Daemon: client, Watch: time.Hour, FS: smokeFS(), DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	d := NewDriver(a, 120, 36)

	pane, err := a.scratchPane(data.RoleScratchTerm)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Archive(pane.Ref(), User); err != nil {
		t.Fatal(err)
	}
	wake(d)

	d.Send(core.CommandEvent{Command: core.Command{ID: CmdScratchToggle, Args: map[string]any{"role": data.RoleScratchTerm}, Actor: User}})
	if sm := a.activeScratch(); sm == nil || sm.paneID != pane.ID {
		t.Fatalf("scratch did not reopen the archived pane: %+v status=%q", sm, a.Status())
	}
	rec, err := store.Get(pane.Ref())
	if err != nil || rec.IsArchived() {
		t.Fatalf("reopened pane is still archived: %+v err=%v", rec, err)
	}

	// A store revision (a key press records pane input) runs the archive reap,
	// and a scheduler tick runs the daemon's reconcile.
	if a.reapArchivedSessions() {
		t.Fatal("the archive reap stopped the reopened pane")
	}
	wake(d)
	if err := srv.Scheduler().Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	wake(d)
	if f, ok, err := client.Snapshot(context.Background(), pane.ID); err != nil || !ok || f.Exited {
		t.Fatalf("reopened pane's session did not survive: ok=%v exited=%v err=%v", ok, f.Exited, err)
	}
	if rec, _ := store.Get(pane.Ref()); rec == nil || rec.IsArchived() || paneEnded(*rec) {
		t.Fatalf("reopened pane was ended: %+v", rec)
	}
	if a.activeScratch() == nil {
		t.Fatal("scratch closed under the reopened pane")
	}
}

// A read of the side terminal that fails is not an exit: the split stays, the
// session is not closed, the pane is not archived, and frames come back once
// the host answers again.
func TestTransientSnapshotErrorDoesNotCloseOrKillSideTerm(t *testing.T) {
	a, d := demoLegacy(t)
	host := &flakyHost{launchCaptureHost: newLaunchCaptureHost()}
	a.panes.Host = host
	a.panes.Term = ptyhost.NewController(host)
	first, ok := a.SelectedPane()
	if !ok {
		t.Fatal("expected a selected pane")
	}
	d.Keys("enter")
	d.Keys("ctrl+a", "t")
	sideID := a.panes.sideSplit[first.ID]
	if sideID == "" || a.Focus() != sideScreen {
		t.Fatalf("side split did not open: side=%q focus=%q status=%q", sideID, a.Focus(), a.Status())
	}
	wake(d)
	if _, held := a.rt.live.frames[sideID]; !held {
		t.Fatal("side terminal has no frame before the failure")
	}

	host.fail = true
	for range 3 {
		wake(d)
	}
	if moved, exited := a.screenMoved(a.State()); moved || len(exited) > 0 {
		t.Fatalf("a failed read reported moved=%v exited=%+v", moved, exited)
	}
	if a.hiddenPaneNeedsRead(sideID) && a.rt.live.panes.prober != nil {
		t.Fatal("a failed probe asked for a read")
	}
	if got := a.panes.sideSplit[first.ID]; got != sideID {
		t.Fatalf("side split closed on a failed read: %q", got)
	}
	if len(host.closes) > 0 {
		t.Fatalf("session closed on a failed read: %v", host.closes)
	}
	if _, held := a.rt.live.frames[sideID]; !held {
		t.Fatal("a failed read dropped the side terminal's frame")
	}
	sideRef := core.Ref{Kind: data.KindPane, ID: sideID}
	if rec, err := a.Store.Get(sideRef); err != nil || rec.IsArchived() || paneEnded(*rec) {
		t.Fatalf("side pane ended on a failed read: %+v err=%v", rec, err)
	}

	host.fail = false
	f := host.frames[sideID]
	f.Revision, f.Lines, f.Plain = f.Revision+1, []string{"% back"}, []string{"% back"}
	host.frames[sideID] = f
	wake(d)
	if got := a.rt.live.frames[sideID]; got.Revision != f.Revision {
		t.Fatalf("frames did not resume: revision %d, want %d", got.Revision, f.Revision)
	}
	if a.panes.sideSplit[first.ID] != sideID || len(host.closes) > 0 {
		t.Fatalf("side split did not survive recovery: split=%v closes=%v", a.panes.sideSplit, host.closes)
	}
}

// A new pane's record does not claim a running process before the host holds
// one: it reads "unknown" while the session is opened (so another client's
// reconcile does not take it for a stale pane) and "running" once it is.
func TestOpenSideSplitCreatesUnknownBeforeOpenAndMarksRunningAfter(t *testing.T) {
	a, d := demoLegacy(t)
	host := &flakyHost{launchCaptureHost: newLaunchCaptureHost()}
	atOpen := map[string]data.Record{}
	host.onOpen = func(id string) {
		if rec, err := a.Store.Get(core.Ref{Kind: data.KindPane, ID: id}); err == nil {
			atOpen[id] = *rec
		}
	}
	a.panes.Host = host
	a.panes.Term = ptyhost.NewController(host)
	first, _ := a.SelectedPane()
	d.Keys("enter")
	d.Keys("ctrl+a", "t")
	sideID := a.panes.sideSplit[first.ID]
	if sideID == "" {
		t.Fatalf("side split did not open: %q", a.Status())
	}
	rec, seen := atOpen[sideID]
	if !seen {
		t.Fatalf("host never opened the side pane: %+v", host.opens)
	}
	if got := rec.Text("runStatus"); got != "unknown" {
		t.Fatalf("runStatus while opening = %q, want unknown", got)
	}
	if paneStaleInDaemon(rec, false) {
		t.Fatal("a pane being opened reads as stale to a reconciling client")
	}
	after, err := a.Store.Get(core.Ref{Kind: data.KindPane, ID: sideID})
	if err != nil || after.Text("runStatus") != "running" {
		t.Fatalf("runStatus after open = %v err=%v, want running", after, err)
	}
}
