package mcpui

import (
	"context"
	"encoding/json"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func TestDataInheritFrom(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	actor := core.Actor{Kind: "agent", ID: "test"}
	mk := func(kind, title string) data.Record {
		rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{"title": title}}, actor)
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}
	src, dst, doc := mk(data.KindLane, "src"), mk(data.KindLane, "dst"), mk(data.KindDocument, "plan")
	if _, _, err := store.Relate(data.RelateInput{From: src.Ref(), Kind: data.RelPlan, To: doc.Ref()}, actor); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{
		"target":    "lane:" + dst.ID,
		"source":    map[string]string{"kind": data.KindLane, "id": src.ID},
		"kinds":     []string{data.RelPlan},
		"direction": "out",
	})
	out, err := NewDataTools(store).Call(context.Background(), actor, ToolInheritFrom, raw)
	if err != nil {
		t.Fatal(err)
	}
	if res := out.(map[string]any)["result"].(data.InheritResult); res.Copied != 1 {
		t.Fatalf("result %+v", res)
	}
	rels, _ := store.Related(dst.Ref(), data.RelPlan, data.Outgoing)
	if len(rels) != 1 || rels[0].To != doc.Ref() {
		t.Fatalf("relations %+v", rels)
	}
}
