package app

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// reapArchivedSessions stops the live session of every pane the store now
// holds as archived, whichever verb archived it (nav, rail, batch, outline,
// undo of a restore). Archiving is a fact in the store; the process follows
// it. Nothing is started: the session is closed, its cached frame and shown
// markers dropped, and an embedded Project Portal child pane that showed it
// is cleared.
func (a *App) reapArchivedSessions() bool {
	if a.Store == nil || a.panes == nil || a.panes.Host == nil {
		return false
	}
	reaped := false
	for id := range a.rt.live.frames {
		rec, err := a.Store.Get(core.Ref{Kind: data.KindPane, ID: id})
		if err != nil || !rec.IsArchived() {
			continue
		}
		a.dropSession(id)
		reaped = true
	}
	return reaped
}

// endArchivedSession stops the session of the archived pane with this id, at
// once and whether or not this client ever showed it: the session is closed
// and the pane marked dead. Without a host only the record is marked. An id
// that is not an archived pane's is left alone.
func (a *App) endArchivedSession(id string) {
	if a.Store == nil {
		return
	}
	if rec, err := a.Store.Get(core.Ref{Kind: data.KindPane, ID: id}); err != nil || !rec.IsArchived() {
		return
	}
	if a.panes != nil && a.panes.Host != nil {
		a.dropSession(id)
		return
	}
	a.markPaneDead(id, paneExitUnknown)
}

// storeRevMoved notes a new store revision n: it reports whether n differs
// from the one drawn; needGen is returned set when archived sessions were
// stopped by it.
func (a *App) storeRevMoved(n int64, needGen bool) (moved, regen bool) {
	l := &a.rt.live
	if n == l.drawn {
		return false, needGen
	}
	l.drawn = n
	if a.reapArchivedSessions() || a.refreshSchemas() {
		needGen = true
	}
	return true, needGen
}

// dropSession closes one pane's session and forgets every cached trace of it,
// and records the end: the pane's runStatus becomes dead at once.
func (a *App) dropSession(id string) {
	delete(a.rt.live.frames, id)
	if a.rt.live.shown == id {
		a.rt.live.shown = ""
	}
	if a.rt.live.shownSide == id {
		a.rt.live.shownSide = ""
	}
	if a.panes.Term != nil {
		a.panes.Term.Forget(id)
	}
	_ = a.panes.Host.Close(id)
	a.markPaneDead(id, paneExitUnknown)
	if a.proj == nil {
		return
	}
	for key, child := range a.proj.childPaneByProject {
		if child == id {
			delete(a.proj.childPaneByProject, key)
		}
	}
}
