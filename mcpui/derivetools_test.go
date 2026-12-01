package mcpui

import (
	"context"
	"encoding/json"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func TestDataDerive(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	actor := core.Actor{Kind: "agent", ID: "test"}
	task, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Fix login", "description": "the details"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{
		"sources":    []any{"task:" + task.ID},
		"targetKind": data.KindNote,
		"inline":     true,
		"fields":     map[string]any{"title": "Inlined"},
	})
	out, err := NewDataTools(store).Call(context.Background(), actor, ToolDerive, raw)
	if err != nil {
		t.Fatal(err)
	}
	rec := out.(map[string]any)["record"].(*data.Record)
	if rec.Kind != data.KindNote || rec.Text("title") != "Inlined" || rec.Text("body") != "the details\n" {
		t.Fatalf("derived %+v", rec)
	}
	if got, _ := rec.RefField("task"); got != task.Ref() {
		t.Fatalf("note.task = %v, want %v", got, task.Ref())
	}
	rels, _ := store.Related(rec.Ref(), data.RelDerivedFrom, data.Outgoing)
	if len(rels) != 1 || rels[0].To != task.Ref() {
		t.Fatalf("derived_from %+v", rels)
	}
}
