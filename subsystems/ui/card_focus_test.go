package ui

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestRichRouteFollowsFocusedCardWithoutColumns(t *testing.T) {
	graph, _, loader, projector := setup(t)
	for i := range 20 {
		graph.add("task", fmt.Sprintf("task%d", i), values.Map{"title": fmt.Sprintf("Card %d", i), "status": "open"})
	}
	page, err := loader.Open(values.Route{View: "rich"})
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		page = page.UpdateRegion(page.FocusID(), func(r values.Region) values.Region {
			return r.Move(values.Motion{Direction: values.DirDown, Unit: values.UnitItem})
		})
	}
	screen := loader.Mount(page)
	tree := projector.Project(screen)
	var focusedCount int
	for _, node := range tree.Nodes() {
		if node.Kind != ochazukeui.KindCard {
			continue
		}
		if collapsed, _ := node.Props["collapsed"].(bool); !collapsed || len(node.Children) != 0 {
			t.Errorf("card %q has expanded content with no columns", node.ID)
		}
		for _, badge := range node.Badges {
			if badge.Tone != "focus" {
				continue
			}
			focusedCount++
			if node.ID != tree.FocusID() || node.Title != "Card 18" {
				t.Errorf("focus badge on %s %q, focus target = %s", node.ID, node.Title, tree.FocusID())
			}
		}
	}
	if focusedCount != 1 {
		t.Fatalf("got %d focus badges, want 1", focusedCount)
	}
	frame, _ := ochazukeui.Render(tree.Root(), ochazukeui.DefaultDarkTheme(), tree.FocusID(), 80, 24)
	var markedCards int
	for _, line := range strings.Split(frame.ANSI, "\n") {
		if strings.Contains(line, "Card 18") && strings.Contains(line, "▸") {
			markedCards++
		}
	}
	if markedCards != 1 {
		t.Fatalf("selected card and focus mark not drawn together exactly once:\n%s", frame.ANSI)
	}
	input := values.NewTextInput("query", "Filter", "", "insert", nil, nil)
	withInput := screen.UpdateFocusedRegion(func(r values.Region) values.Region {
		return r.WithInput(input)
	})
	assertNoCardFocus(t, projector, withInput)
	editRef := values.Ref{Kind: "task", ID: "t1"}
	overlay, err := loader.Open(values.Route{View: "edit", Ref: &editRef})
	if err != nil {
		t.Fatal(err)
	}
	assertNoCardFocus(t, projector, screen.Push(overlay))
}

func assertNoCardFocus(t *testing.T, projector *Projector, screen values.Screen) {
	t.Helper()
	tree := projector.Project(screen)
	for _, node := range tree.Nodes() {
		if node.Kind != ochazukeui.KindCard {
			continue
		}
		if node.ID == tree.FocusID() {
			t.Errorf("card %q retained focus outside its region", node.ID)
		}
		for _, badge := range node.Badges {
			if badge.Tone == "focus" {
				t.Errorf("unfocused card %q renders a focus badge", node.ID)
			}
		}
	}
}

func TestCardsExpandOnlySelectedRecordWithFields(t *testing.T) {
	graph, views, _, _ := setup(t)
	set, err := graph.Query(values.QuerySpec{Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}
	nav := values.NewNav("Tasks", set)
	cards, err := views.Build("cards", values.ViewInput{
		Nav: &nav, Params: values.Map{"columns": []string{"title", "status"}, "focused": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if target := cards.Props["focusTarget"]; target != cards.Children[0].ID {
		t.Errorf("focus target = %v, want %s", target, cards.Children[0].ID)
	}
	for i, node := range cards.Children {
		wantFields := 0
		if i == 0 {
			wantFields = 1
		}
		if len(node.Children) != wantFields || node.Props["collapsed"] != (wantFields == 0) {
			t.Errorf("card %s fields=%d collapsed=%v, want %d fields", node.ID, len(node.Children), node.Props["collapsed"], wantFields)
		}
	}
}
