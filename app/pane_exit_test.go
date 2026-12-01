package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/data"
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
