package ui

import (
	"testing"

	"ofam.dev/matomeru/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestTextInputProjectsRuneCursor(t *testing.T) {
	_, _, loader, proj := setup(t)
	page, _ := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	id := page.Regions()[0].ID()
	original := loader.Mount(page).UpdateRegion(id, func(r values.Region) values.Region {
		return r.WithInput(values.NewTextInput("input", "/", "a界🙂z", "insert", nil, nil).CharBack().CharBack())
	})
	for _, normal := range []bool{false, true} {
		screen := original
		want := 2
		if normal {
			screen = screen.UpdateFocusedText(values.TextInput.EnterNormal)
			want = 1
		}
		node, ok := findNode(proj.Project(screen).Root(), "z0/"+id+"/input")
		if !ok || node.Kind != ochazukeui.KindInput {
			t.Fatalf("input = %#v", node)
		}
		if cursor, ok := node.Props["cursor"].(int); !ok || cursor != want {
			t.Fatalf("cursor = %#v, want integer rune offset %d", node.Props["cursor"], want)
		}
	}
}

func TestComposerProjectsRuneCursor(t *testing.T) {
	for _, params := range []values.Map{{"value": "a界🙂"}, {"value": "a界🙂", "cursor": 1}} {
		node, err := buildComposer(values.ViewInput{Params: params})
		if err != nil {
			t.Fatal(err)
		}
		want := values.Args(params).Int("cursor", 3)
		if cursor, ok := node.Children[0].Props["cursor"].(int); !ok || cursor != want {
			t.Fatal(node.Children[0].Props)
		}
	}
}

func TestMarkdownUsesSharedScrollContainer(t *testing.T) {
	node, err := buildMarkdown(values.ViewInput{Params: values.Map{"markdown": "one\ntwo\nthree", "scroll": 2}})
	if err != nil {
		t.Fatal(err)
	}
	if node.Kind != ochazukeui.KindScroll || node.Props["offset"] != 2 || len(node.Children) != 1 || node.Children[0].Kind != ochazukeui.KindMarkdown {
		t.Fatalf("markdown viewport = %#v", node)
	}
	if node.Children[0].Props["markdown"] != "one\ntwo\nthree" {
		t.Fatal("projection discarded source text")
	}
}
