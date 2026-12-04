package mcpui

import (
	"context"
	"encoding/json"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// data.update with over writes every member of the list, and the answer
// names each member's result.
func TestDataToolOverList(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	agent := core.Actor{Kind: "agent", ID: "test"}
	list, _, _ := store.Create(data.CreateInput{Kind: "list", Fields: map[string]any{}}, agent)
	var members []core.Ref
	for _, kind := range []string{data.KindTask, data.KindNote} {
		rec, _, _ := store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{"title": kind}}, agent)
		members = append(members, rec.Ref())
		if _, _, err := store.Relate(data.RelateInput{From: list.Ref(), Kind: "member", To: rec.Ref()}, agent); err != nil {
			t.Fatal(err)
		}
	}
	raw := json.RawMessage(`{"over":"list:` + list.ID + `","fields":{"starStatus":"starred"}}`)
	out, err := NewDataTools(store).Call(context.Background(), agent, ToolUpdate, raw)
	if err != nil {
		t.Fatal(err)
	}
	if res, ok := out.(OverResult); !ok || res.Done != 2 || res.Failed != 0 {
		t.Fatalf("answer %#v", out)
	}
	for _, ref := range members {
		if rec, _ := store.Get(ref); rec.StarStatus != data.StarStarred {
			t.Fatalf("%s not starred", data.RefText(ref))
		}
	}
}
