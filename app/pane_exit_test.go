package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/data"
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
