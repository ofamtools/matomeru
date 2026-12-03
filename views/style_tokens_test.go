package views

import "testing"

// A Project Nav row draws in the token its facts name.
func TestProjectNavRowCarriesRowToken(t *testing.T) {
	item := ProjectNavSection{Key: "pane.p1", Label: "neon: design", Facts: map[string]any{FactRowToken: "budget.over.nav", "overBudget": true}}
	row := projectNavRow(item, "", true, ProjectNavOptions{})
	if row.Props["rowToken"] != "budget.over.nav" || row.Tone != "budget.over.nav" || row.Facts["overBudget"] != true {
		t.Fatalf("row: props %v tone %q facts %v", row.Props["rowToken"], row.Tone, row.Facts)
	}
	children := appendProjectNavChildren(nil, []ProjectNavNode{
		{ID: "p1", Section: "panes", Label: "neon: design", Facts: map[string]any{FactRowToken: "budget.warn.nav"}},
		{ID: "p2", Section: "panes", Label: "claude: parser"},
	}, 0, true, nil)
	if children[0].Props["rowToken"] != "budget.warn.nav" || children[0].Tone != "budget.warn.nav" {
		t.Fatalf("child row: props %v tone %q", children[0].Props["rowToken"], children[0].Tone)
	}
	if _, ok := children[1].Props["rowToken"]; ok || children[1].Tone == "budget.warn.nav" {
		t.Fatalf("a row with no token was styled: %v %q", children[1].Props, children[1].Tone)
	}
}
