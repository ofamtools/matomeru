package mcpui

import (
	"context"
	"encoding/json"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// Records the create tools make for a pane with an active turn link to that
// turn; without an ActiveTurn lookup nothing is linked.
func TestCreateToolsLinkToActiveTurn(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	actor := core.Actor{Kind: "agent", ID: "test"}
	pane, _, err := store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{"title": "worker"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	turn, _, err := store.Create(data.CreateInput{Kind: data.KindTurn, Fields: map[string]any{"title": "t", "pane": pane.Ref()}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	box := NewToolbox(store, nil)
	box.Getenv = func(string) string { return "" }
	ctx := WithPaneID(context.Background(), pane.ID)
	call := func(name string, args any) {
		t.Helper()
		raw, _ := json.Marshal(args)
		if _, err := box.Call(ctx, actor, name, raw); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	spawned := func() map[string]int {
		rels, err := store.Related(turn.Ref(), data.RelSpawnedBy, data.Incoming)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int{}
		for _, r := range rels {
			out[r.From.Kind]++
		}
		return out
	}

	call(ToolCreateDocument, map[string]any{"title": "before turns are wired"})
	if got := spawned(); len(got) != 0 {
		t.Fatalf("linked without ActiveTurn: %v", got)
	}

	box.ActiveTurn = func(p string) string {
		if p == pane.ID {
			return turn.ID
		}
		return ""
	}
	call(ToolCreateDocument, map[string]any{"title": "plan"})
	call(ToolCreate, map[string]any{"kind": data.KindNote, "fields": map[string]any{"title": "jot"}})
	call(ToolAddContext, map[string]any{"value": "https://example.com/x"})
	call(ToolLaneStart, map[string]any{"title": "lane", "pane": pane.ID})
	call(ToolCreatePage, map[string]any{"title": "page", "root": map[string]any{"kind": "markdown"}})
	got := spawned()
	for _, kind := range []string{data.KindDocument, data.KindNote, data.KindContext, data.KindLane, "ui.page"} {
		if got[kind] != 1 {
			t.Fatalf("spawnedBy sources = %v, want one %s", got, kind)
		}
	}
	// A pane with no active turn links nothing.
	call(ToolCreateDocument, map[string]any{"title": "other", "pane": "elsewhere"})
	if spawned()[data.KindDocument] != 1 {
		t.Fatal("a document of a pane without a turn was linked")
	}
}
