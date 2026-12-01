package app

import (
	"context"
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
)

// paneExitUnknown is the exit code recorded when a pane is found ended without
// a reported status (it exited while no client was watching).
const paneExitUnknown = -1

// paneEnded reports whether a pane record says its process is gone. "dead" is
// the value every writer uses; "exited" is the legacy spelling older records
// and daemon telemetry carry. Both mean the same thing: one final state.
func paneEnded(rec data.Record) bool {
	st := rec.Text("runStatus")
	return st == "dead" || st == "exited"
}

// finishPaneExit is the one record-side handling of an exited pane: it marks
// the pane dead (keeping its task link and pages), archives it when
// terminal.autoArchiveOnExit is on, and drops its cached frames. closeHost
// also closes the live session; pass false when the host no longer has it.
// It never starts a process. It returns the pane title and whether it archived.
func (a *App) finishPaneExit(paneID string, exitCode int, closeHost bool) (title string, archived, ok bool) {
	if a.Store == nil || paneID == "" {
		return "", false, false
	}
	ref := core.Ref{Kind: data.KindPane, ID: paneID}
	rec, err := a.Store.Get(ref)
	if err != nil {
		return "", false, false
	}
	title = views.Title(a.schema(data.KindPane), *rec)
	a.markPaneDead(paneID, exitCode)
	if !a.cfg.Settings.Bool(SetAutoArchiveExited, true) || rec.ArchiveStatus == data.ArchiveArchived {
		return title, false, true
	}
	_, _, _ = a.Store.Archive(ref, daemonSyncActor)
	delete(a.rt.live.frames, paneID)
	if a.rt.live.shown == paneID {
		a.rt.live.shown = ""
	}
	if a.panes.Term != nil {
		a.panes.Term.Forget(paneID)
	}
	if closeHost && a.panes.Host != nil {
		_ = a.panes.Host.Close(paneID)
	}
	return title, true, true
}

// reconcileEndedPane routes a pane found ended outside the live session watch
// (TUI was closed, daemon upgrade, daemon-reported exit) through finishPaneExit.
func (a *App) reconcileEndedPane(rec data.Record, exitCode int, closeHost bool) {
	if rec.IsArchived() && paneEnded(rec) {
		return
	}
	title, archived, ok := a.finishPaneExit(rec.ID, exitCode, closeHost)
	if ok && archived {
		a.say("%s", fmt.Sprintf("pane %q exited · archived", title))
	}
}

// paneStaleInDaemon reports whether a pane record absent from the daemon still
// claims a live process (any state only a live process can be in), or already
// ended while staying active, so reconcile must run the exit handling for it.
// noLivePanes is true when the daemon holds no pane at all.
func paneStaleInDaemon(rec data.Record, noLivePanes bool) bool {
	if noLivePanes || rec.Text("pid") != "" || paneEnded(rec) {
		return true
	}
	switch rec.Text("runStatus") {
	case "running", "waiting", "idle", "done", "needs_you":
		return true
	}
	return false
}

// paneProcessGone reports whether pane rec has no running process by its
// record or the daemon's telemetry.
func (a *App) paneProcessGone(rec data.Record) bool {
	if st := strings.ToLower(strings.TrimSpace(rec.Text("runStatus"))); st == "dead" || st == "exited" {
		return true
	}
	if pt := a.paneTelemetry(rec.ID); pt != nil {
		if st := strings.ToLower(strings.TrimSpace(pt.State)); st == "dead" || st == "exited" {
			return true
		}
	}
	return false
}

// daemonLiveSessions lists, in one call, the panes the attached daemon holds
// a running process for. attached is false without a daemon, or when it does
// not answer: then the records are all there is to go by.
func (a *App) daemonLiveSessions() (sessions map[string]bool, attached bool) {
	client := a.daemonClient()
	if client == nil || a.panes == nil || a.panes.Host == nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), daemonRPCTimeout)
	defer cancel()
	infos, err := client.List(ctx)
	if err != nil {
		return nil, false
	}
	sessions = make(map[string]bool, len(infos))
	for _, info := range infos {
		sessions[info.ID] = !info.Exited
	}
	return sessions, true
}

// paneSessionGone reports whether the attached daemon holds no live process
// for paneID: no session, or one that exited. It is false without a daemon,
// where the record is all there is to go by.
func (a *App) paneSessionGone(paneID string) bool {
	if a.panes == nil || a.panes.Host == nil || a.daemonClient() == nil {
		return false
	}
	if prober, ok := a.panes.Host.(paneExitProber); ok {
		exited, _, held := prober.ExitStatus(paneID)
		return !held || exited
	}
	f, held := a.panes.Host.Snapshot(paneID)
	return !held || f.Exited
}
