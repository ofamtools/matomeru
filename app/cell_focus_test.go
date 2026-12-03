package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
)

// On a record page the focus is a cell: j from the header lands on a value
// cell, h and l move between a row's name and value cells, j and k keep the
// column, h at the name cell goes back to the list, enter on a name opens
// the field's record and enter on a value edits it in place.
// show.cellFocus off gives back one focusable row each.
func TestRecordPageCellFocus(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{SetOutlineStartCollapsed: false})
	rec := mkRec(t, a, data.KindLane, map[string]any{"title": "Cell lane", "branch": "main", "repo": "matomeru"})
	id := openIndexPage(t, a, d, data.KindLane)
	_ = rec
	d.Keys("enter")
	pane := "index:lane/noun.detail/"
	if !strings.HasPrefix(a.Focus(), pane) {
		t.Fatalf("enter did not focus the record pane: %q", a.Focus())
	}
	col := func() int {
		view := a.View(a.State())
		n := view.Find(a.Focus())
		if n == nil {
			return -1
		}
		c, ok := n.Facts[views.FactCellCol].(int)
		if !ok {
			return -1
		}
		return c
	}
	for i := 0; i < 6 && col() < 0; i++ {
		d.Keys("j")
	}
	if col() != views.CellColValue || !strings.HasPrefix(a.Focus(), pane+"show.prop.") {
		t.Fatalf("j into the fields did not land on a value cell: %q (col %d)", a.Focus(), col())
	}
	value := strings.TrimPrefix(a.Focus(), pane+"show.prop.")
	d.Keys("h")
	if a.Focus() != pane+"show.name."+value {
		t.Fatalf("h did not move to the name cell: %q", a.Focus())
	}
	d.Keys("j")
	if col() != views.CellColName {
		t.Fatalf("j left the name column: %q (col %d)", a.Focus(), col())
	}
	d.Keys("k", "l")
	if a.Focus() != pane+"show.prop."+value {
		t.Fatalf("k then l did not come back to the value cell: %q", a.Focus())
	}
	d.Keys("j", "k")
	if a.Focus() != pane+"show.prop."+value {
		t.Fatalf("j then k did not keep the value column: %q", a.Focus())
	}
	d.Keys("h", "h")
	if a.Focus() != id {
		t.Fatalf("h at the name cell did not go back to the list: %q", a.Focus())
	}

	// enter on a value edits it in place; enter on a name opens the field.
	// (h last chose the name column; the walk below goes by value cells.)
	a.nav.cellCol = views.CellColValue
	d.Keys("e")
	focusRecordPageRow(t, a, d, "show.prop.branch")
	d.Keys("enter")
	if a.Mode() != ModeFieldEdit {
		t.Fatalf("enter on the value cell did not edit in place (mode %q)", a.Mode())
	}
	d.Keys("esc")
	focusRecordPageRow(t, a, d, "show.prop.branch")
	d.Keys("h")
	a.viewMemo.overlayGen++
	if a.Focus() != recordPagePrefix+"show.name.branch" {
		t.Fatalf("h in the modal did not move to the name cell: %q", a.Focus())
	}
	fields := listDefinitions(t, a, kindField) // the app reads its sources in the background
	a.ext.readCache.Put(kindField, fields, len(fields))
	d.Keys("enter")
	if ref, ok := a.activeShowRef(a.State()); !ok || ref.Kind != views.KindField || ref.ID != data.KindLane+".branch" {
		t.Fatalf("enter on the name cell did not open the field record: %v %v (modal %q, status %q)", ref, ok, a.Modal(), a.Status())
	}

	setAppSetting(a, SetShowCellFocus, false)
	if view := a.recordPage(rec.Ref(), "", 120); view.ByID("show.name.branch") != nil || view.ByID("show.prop.branch") == nil {
		t.Fatalf("show.cellFocus=false still splits the rows")
	}
}
