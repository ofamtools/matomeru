package daemon

import (
	"context"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

type paneStateFixture struct {
	t      *testing.T
	store  *data.Store
	srv    *Server
	client *Client
}

func newPaneStateFixture(t *testing.T) *paneStateFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	srv, client := startTestServer(t, Config{Store: store, DisableMCP: true, ApprovalTimeout: 5 * time.Second})
	return &paneStateFixture{t: t, store: store, srv: srv, client: client}
}

func (f *paneStateFixture) pane(id string, fields map[string]any) data.Record {
	f.t.Helper()
	all := map[string]any{"title": id}
	for k, v := range fields {
		all[k] = v
	}
	rec, _, err := f.store.Create(data.CreateInput{Kind: data.KindPane, ID: id, Fields: all}, core.Actor{Kind: "user", ID: "owner"})
	if err != nil {
		f.t.Fatal(err)
	}
	return *rec
}

func (f *paneStateFixture) rec(id string) data.Record {
	f.t.Helper()
	rec, err := f.store.Get(core.Ref{Kind: data.KindPane, ID: id})
	if err != nil {
		f.t.Fatal(err)
	}
	return *rec
}

func (f *paneStateFixture) open(id, cmd string) {
	f.t.Helper()
	if err := f.client.Open(context.Background(), OpenRequest{ID: id, Cmd: cmd, Cols: 40, Rows: 10}); err != nil {
		f.t.Fatalf("open %s: %v", id, err)
	}
}

func (f *paneStateFixture) hook(id, state string) {
	f.t.Helper()
	if _, err := f.client.HookEvent(context.Background(), HookEvent{PaneID: id, Harness: "claude", Kind: HookKindState, State: state}); err != nil {
		f.t.Fatalf("hook %s %s: %v", id, state, err)
	}
}

func (f *paneStateFixture) waitRunStatus(id, want string) data.Record {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec := f.rec(id)
		if rec.Text("runStatus") == want {
			return rec
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("pane %s runStatus = %q, want %q", id, rec.Text("runStatus"), want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (f *paneStateFixture) isLive(id string) bool {
	f.srv.mu.Lock()
	defer f.srv.mu.Unlock()
	return f.srv.panes[id] != nil
}

// Hook states and pending approvals are written to pane.runStatus; an
// unchanged state, an archived pane and an ended pane are never written.
func TestPaneHookStatePersistsWithoutNoOpWrites(t *testing.T) {
	f := newPaneStateFixture(t)
	ctx := context.Background()
	f.pane("p1", map[string]any{"runStatus": "running"})

	f.hook("p1", StateIdle)
	if got := f.rec("p1").Text("runStatus"); got != StateIdle {
		t.Fatalf("after idle hook runStatus = %q", got)
	}
	rev := f.rec("p1").ChangeSetNumber
	f.srv.persistPaneState("p1")
	f.srv.persistPaneState("unknown-pane")
	if got := f.rec("p1").ChangeSetNumber; got != rev {
		t.Fatalf("unchanged state wrote the record: revision %d -> %d", rev, got)
	}

	f.hook("p1", StateRunning)
	res := make(chan string, 1)
	go func() {
		r, err := f.client.HookEvent(ctx, HookEvent{PaneID: "p1", Kind: HookKindApproval, RequestID: "apr-1", Tool: "Bash"})
		if err != nil {
			res <- err.Error()
			return
		}
		res <- r.Decision
	}()
	f.waitRunStatus("p1", StateNeedsYou)
	if err := f.client.ResolveApproval(ctx, "apr-1", DecisionAllow, ""); err != nil {
		t.Fatal(err)
	}
	if got := <-res; got != DecisionAllow {
		t.Fatalf("approval decision = %q", got)
	}
	f.waitRunStatus("p1", StateRunning)

	f.pane("gone", map[string]any{"runStatus": "dead"})
	f.hook("gone", StateIdle)
	if got := f.rec("gone").Text("runStatus"); got != "dead" {
		t.Fatalf("ended pane runStatus = %q, want dead", got)
	}
	arch := f.pane("arch", map[string]any{"runStatus": "running"})
	if _, _, err := f.store.Archive(arch.Ref(), daemonActor); err != nil {
		t.Fatal(err)
	}
	f.hook("arch", StateIdle)
	if got := f.rec("arch").Text("runStatus"); got != "running" {
		t.Fatalf("archived pane runStatus = %q, want it untouched by a hook", got)
	}
}

func TestPaneCloseMarksDead(t *testing.T) {
	f := newPaneStateFixture(t)
	f.pane("p1", map[string]any{"runStatus": "running"})
	f.open("p1", "exec cat")
	f.hook("p1", StateIdle)
	if err := f.client.Close(context.Background(), "p1"); err != nil {
		t.Fatal(err)
	}
	if got := f.rec("p1").Text("runStatus"); got != "dead" {
		t.Fatalf("closed pane runStatus = %q, want dead", got)
	}
	if st := f.srv.telemetry.effectiveState("p1"); st != "" {
		t.Fatalf("closed pane kept telemetry state %q", st)
	}
}

// A pane whose process exits is marked dead with its exit code, and a pane
// opened again leaves "dead" so its agent state is tracked again.
func TestPaneProcessExitMarksDeadAndReopenTracksAgain(t *testing.T) {
	f := newPaneStateFixture(t)
	f.pane("p1", map[string]any{"runStatus": "running"})
	f.open("p1", "exit 3")
	rec := f.waitRunStatus("p1", "dead")
	if code := data.Text(rec.Fields["exitCode"]); code != "3" {
		t.Fatalf("exitCode = %q, want 3", code)
	}
	if err := f.client.Close(context.Background(), "p1"); err != nil {
		t.Fatal(err)
	}
	f.open("p1", "exec cat")
	if got := f.rec("p1").Text("runStatus"); got != "unknown" {
		t.Fatalf("reopened pane runStatus = %q, want unknown", got)
	}
	f.hook("p1", StateIdle)
	if got := f.rec("p1").Text("runStatus"); got != StateIdle {
		t.Fatalf("reopened pane hook state = %q, want idle", got)
	}
}

// Reconcile: an archived pane with a live session is closed and marked dead,
// an archived pane without one is marked dead, and a live pane's drifted
// state is written.
func TestReconcilePaneStatesFollowsArchiveAndDrift(t *testing.T) {
	f := newPaneStateFixture(t)
	liveArch := f.pane("live-arch", map[string]any{"runStatus": "running"})
	f.open("live-arch", "exec cat")
	f.hook("live-arch", StateRunning)
	ghost := f.pane("ghost", map[string]any{"runStatus": "running"})
	for _, rec := range []data.Record{liveArch, ghost} {
		if _, _, err := f.store.Archive(rec.Ref(), daemonActor); err != nil {
			t.Fatal(err)
		}
	}
	f.pane("drift", map[string]any{"runStatus": "running"})
	f.open("drift", "exec cat")
	f.hook("drift", StateDone)
	if _, _, err := f.store.Patch(data.PatchInput{Ref: core.Ref{Kind: data.KindPane, ID: "drift"}, Fields: map[string]any{"runStatus": "running"}}, daemonActor); err != nil {
		t.Fatal(err)
	}
	f.pane("shell", map[string]any{"runStatus": "unknown"})
	f.open("shell", "exec cat")

	f.srv.afterSchedulerTick(context.Background(), time.Now())

	if f.isLive("live-arch") {
		t.Fatal("archived pane still has a live session")
	}
	if _, ok := f.srv.host.Snapshot("live-arch"); ok {
		t.Fatal("archived pane's PTY was not closed")
	}
	for id, want := range map[string]string{"live-arch": "dead", "ghost": "dead", "drift": StateDone, "shell": "unknown"} {
		if got := f.rec(id).Text("runStatus"); got != want {
			t.Errorf("pane %s runStatus = %q, want %q", id, got, want)
		}
	}
	if !f.isLive("drift") || !f.isLive("shell") {
		t.Fatal("reconcile closed an active pane")
	}
}
