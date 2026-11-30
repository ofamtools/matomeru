package daemon

import (
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The handoff summarizer hears about a pane once per crossing from ok into
// warn or over, not on every hook event while the pane stays over budget.
func TestPaneBudgetWarnEdgeNotesHandoffOnce(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	pane, _, err := store.Create(data.CreateInput{
		Kind:   data.KindPane,
		Fields: map[string]any{"title": "claude worker", "harness": "claude"},
	}, core.Actor{Kind: "user", ID: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(Config{Store: store, DisableMCP: true, SchedulerInterval: -1})
	if err != nil {
		t.Fatal(err)
	}
	var warned []string
	srv.budget.warn = func(id string) { warned = append(warned, id) }

	// Default budget: warn at 70% of the context used, over at 85%.
	for i, step := range []struct {
		pctUsed float64
		calls   int
	}{{10, 0}, {75, 1}, {80, 1}, {90, 1}, {10, 1}, {90, 2}} {
		resp, _ := srv.handleRequest(Request{
			Op: OpHookEvent, PaneID: pane.ID, Harness: "claude", Kind: HookKindActivity, State: StateRunning,
			Usage: &data.UsageSnapshot{Model: "claude-opus-4-5", ContextPctUsed: step.pctUsed},
		})
		if !resp.OK {
			t.Fatalf("step %d: hook_event failed: %+v", i, resp)
		}
		if len(warned) != step.calls {
			t.Fatalf("step %d (%.0f%% used): budget warn calls = %v, want %d", i, step.pctUsed, warned, step.calls)
		}
	}
	if warned[0] != pane.ID {
		t.Fatalf("warned pane = %q, want %q", warned[0], pane.ID)
	}
}
