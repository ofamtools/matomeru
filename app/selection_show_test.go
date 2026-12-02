package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// An index page's right pane is the focused record's Show page (props, then
// its relations): l at the list's edge moves the focus into it, its border
// takes the focus, e edits the shown record, n in a relation section makes a
// related record, and h or esc go back to the list.
func TestIndexSelectionPaneIsShowPage(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{SetOutlineStartCollapsed: false})
	parent := mkRec(t, a, data.KindLane, map[string]any{"title": "Parent lane"})
	child := mkRec(t, a, data.KindLane, map[string]any{"title": "Child lane", "parentLane": parent.Ref()})
	id := openIndexPage(t, a, d, data.KindLane)
	a.trees.indexModel(id).Reveal(parent.ID)
	d.Keys("j", "l") // on a leaf, l folds nothing and spills right
	pane := "index:lane/noun.detail/"
	if !strings.HasPrefix(a.Focus(), pane) {
		t.Fatalf("l did not move the focus into the Show pane: focus %q\n%s", a.Focus(), d.Frame())
	}
	if got, ok := a.subject(a.State(), core.Command{}); !ok || got != child.Ref() {
		t.Fatalf("pane subject = %v, want %v", got, child.Ref())
	}
	view := a.View(a.State())
	if view.ByID(pane+showHeader) == nil || view.ByID(showHeader) != nil {
		t.Fatalf("the pane's Show page IDs are not the panel's own")
	}
	if text := ui.ExportMarkdown(*view.ByID("index:lane/noun.detail")); !strings.Contains(text, "Parent lane") {
		t.Fatalf("the pane does not show the child's relations:\n%s", text)
	}
	d.Keys("e")
	if rf := a.activeRecordForm(); rf == nil || rf.ref == nil || *rf.ref != child.Ref() {
		t.Fatalf("e in the pane did not edit the shown record (status %q)", a.Status())
	}
	for i := 0; i < 3 && a.Modal() != ""; i++ {
		d.Keys("esc")
	}
	d.Keys("esc")
	if a.Focus() != id {
		t.Fatalf("esc in the pane left the focus on %q, want the list %q", a.Focus(), id)
	}
}

// pages.selectionShow=false draws the summary instead of the Show page.
func TestIndexSelectionPaneSummarySetting(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{SetPageSelectionShow: false})
	mkRec(t, a, data.KindLane, map[string]any{"title": "Only lane"})
	openIndexPage(t, a, d, data.KindLane)
	view := a.View(a.State())
	if view.ByID("index:lane/noun.detail/"+showHeader) != nil || view.ByID("index:lane/noun.detail.props") == nil {
		t.Fatalf("with pages.selectionShow off the pane is not the summary:\n%s", d.Frame())
	}
}
