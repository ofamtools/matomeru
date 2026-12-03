package mcpui

import (
	"context"
	"encoding/json"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// TestRelationMoveTool moves a relation through data.relation.move, with a
// "kind:id" source and a {kind, id} target.
func TestRelationMoveTool(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	actor := core.Actor{Kind: "agent", ID: "w1"}
	src, _, _ := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "source"}}, actor)
	var targets []core.Ref
	for _, title := range []string{"a", "b", "c"} {
		note, _, _ := store.Create(data.CreateInput{Kind: data.KindNote, Fields: map[string]any{"title": title}}, actor)
		targets = append(targets, note.Ref())
		if _, _, err := store.Relate(data.RelateInput{From: src.Ref(), Kind: "list", To: note.Ref()}, actor); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := json.Marshal(map[string]any{"from": data.RefText(src.Ref()), "relation": "list", "to": targets[2], "where": "top"})
	out, err := NewDataTools(store).Call(context.Background(), actor, ToolRelationMove, raw)
	if err != nil {
		t.Fatalf("data.relation.move: %v", err)
	}
	if res := out.(data.RelationMoveResult); !res.Moved || res.From != 3 || res.To != 1 || res.ChangeSet == nil || res.ChangeSet.Actor.ID != "w1" {
		t.Fatalf("data.relation.move result %+v", res)
	}
	rels, _ := store.Related(src.Ref(), "list", data.Outgoing)
	if len(rels) != 3 || rels[0].To != targets[2] || rels[1].To != targets[0] {
		t.Fatalf("order after move: %+v", rels)
	}
}
