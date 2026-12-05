package mcpui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func TestDataMapFormatsAndPublish(t *testing.T) {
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
	task, lane, doc := mk(data.KindTask, "Ship maps"), mk(data.KindLane, `Map "lane"`), mk(data.KindDocument, "Spec")
	for _, r := range []data.RelateInput{
		{From: lane.Ref(), Kind: "track", To: task.Ref()},
		{From: lane.Ref(), Kind: data.RelPlan, To: doc.Ref()},
	} {
		if _, _, err := store.Relate(r, actor); err != nil {
			t.Fatal(err)
		}
	}
	box := NewToolbox(store, nil)
	box.Getenv = func(string) string { return "" }
	if !box.HasTool(ToolMap) {
		t.Fatal("data.map not listed")
	}
	call := func(args map[string]any) *MapResult {
		t.Helper()
		raw, _ := json.Marshal(args)
		out, err := box.Call(context.Background(), actor, ToolMap, raw)
		if err != nil {
			t.Fatalf("data.map %v: %v", args, err)
		}
		return out.(*MapResult)
	}

	js := call(map[string]any{"ref": "task:" + task.ID})
	if js.Format != MapFormatJSON || js.Text != "" || len(js.Map.Nodes) != 3 || len(js.Map.Edges) != 2 {
		t.Fatalf("json map %+v", js)
	}
	for format, want := range map[string]string{
		MapFormatMD:      "# Map: task:" + task.ID,
		MapFormatMermaid: `["lane: Map #quot;lane#quot; (planned)"]`,
		MapFormatTree:    "track ← lane:" + lane.ID,
	} {
		res := call(map[string]any{"kind": data.KindTask, "id": task.ID, "format": format, "dir": "both", "depth": 2})
		if !strings.Contains(res.Text, want) {
			t.Errorf("%s lacks %q:\n%s", format, want, res.Text)
		}
	}

	pub := call(map[string]any{"ref": map[string]string{"kind": data.KindLane, "id": lane.ID}, "depth": 1, "publishPage": true, "pane": "p1", "task": task.ID})
	if pub.Page == nil {
		t.Fatal("no page published")
	}
	page, err := store.Get(pub.Page.Ref)
	if err != nil {
		t.Fatal(err)
	}
	root, err := PageRoot(*page)
	if err != nil {
		t.Fatal(err)
	}
	if md, _ := root.Props["markdown"].(string); !strings.Contains(md, "```mermaid") || page.Text("slug") != "map-lane-"+strings.ToLower(lane.ID) {
		t.Fatalf("page slug %q root %+v", page.Text("slug"), root)
	}
	if ref, _ := page.RefField("task"); ref.ID != task.ID {
		t.Fatalf("page task %v", ref)
	}
	again := call(map[string]any{"ref": "lane:" + lane.ID, "depth": 2, "publishPage": true, "pane": "p1"})
	if again.Page == nil || again.Page.ID != pub.Page.ID {
		t.Fatalf("republish made a new page: %+v vs %+v", again.Page, pub.Page)
	}

	for _, bad := range []map[string]any{{}, {"ref": "task:" + task.ID, "format": "svg"}, {"ref": "task:" + task.ID, "dir": "up"}} {
		raw, _ := json.Marshal(bad)
		if _, err := box.Call(context.Background(), actor, ToolMap, raw); err == nil {
			t.Errorf("data.map %v: no error", bad)
		}
	}
}
