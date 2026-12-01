package mcpui

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// data.undo takes back one change set and keeps a field a later one wrote.
func TestDataUndoKeepsLaterField(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	user := core.Actor{Kind: "user", ID: "owner"}
	rec, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "first"}}, user)
	if err != nil {
		t.Fatal(err)
	}
	_, a, _ := store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: map[string]any{"title": "second", "notes": "added"}}, user)
	if _, _, err := store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: map[string]any{"title": "third"}}, user); err != nil {
		t.Fatal(err)
	}
	out, err := NewDataTools(store).Call(context.Background(), core.Actor{}, ToolUndo, json.RawMessage(fmt.Sprintf(`{"changeSet": %d}`, a.Number)))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(*UndoToolResult).Results
	got, _ := store.Get(rec.Ref())
	if len(res) != 1 || len(res[0].Kept) != 1 || got.Text("title") != "third" || got.Fields["notes"] != nil {
		t.Fatalf("results %+v, record %v", res, got.Fields)
	}
}
