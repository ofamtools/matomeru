package mcpui

import (
	"context"
	"encoding/json"
	"testing"

	"ofam.dev/matomeru/data"
)

func TestWorkIdeasToolbox(t *testing.T) {
	f := setup(t)
	box := NewToolbox(f.store, f.r)
	call := func(name string) WorkIdeaResult {
		t.Helper()
		if !box.HasTool(name) {
			t.Fatalf("tool not registered: %s", name)
		}
		raw, _ := json.Marshal(WorkIdeaArgs{ID: f.task.ID})
		got, err := box.Call(context.Background(), owner, name, raw)
		if err != nil {
			t.Fatal(err)
		}
		return got.(WorkIdeaResult)
	}
	call(ToolWorkIdeaMark)
	source, _ := f.store.Get(f.task.Ref())
	if data.Readiness(*source) != data.ReadinessIdea {
		t.Fatal("MCP mark did not change readiness")
	}
	first, second := call(ToolWorkIdeaPromote), call(ToolWorkIdeaPromote)
	if len(first.Tasks) != 1 || len(second.Tasks) != 1 || first.Tasks[0].ID == second.Tasks[0].ID {
		t.Fatalf("MCP promotion = %+v %+v", first, second)
	}
	call(ToolWorkMarkReviewed)
	if _, err := f.store.UndoLast(owner); err != nil {
		t.Fatal(err)
	}
	source, _ = f.store.Get(f.task.Ref())
	if data.IsOwnerReviewed(*source) {
		t.Fatal("MCP review was not undoable")
	}
	if _, err := box.Call(context.Background(), owner, ToolWorkIdeaMark, json.RawMessage(`{}`)); err == nil {
		t.Fatal("MCP silently accepted no task IDs")
	}
}
