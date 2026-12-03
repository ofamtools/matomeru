package app

import (
	"fmt"
	"testing"

	"ofam.dev/matomeru/mcpui"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/ui"
)

// bigTablePage opens an agent-made ui.page holding one plain table of n rows
// and returns the app, its driver, the page id and the focused table id.
func bigTablePage(t *testing.T, n int) (*App, *Driver, string, string) {
	t.Helper()
	a, d := demoLegacy(t)
	pane, ok := a.SelectedPane()
	if !ok {
		t.Fatal("expected selected pane")
	}
	rows := make([]any, n)
	for i := range rows {
		rows[i] = map[string]any{"n": fmt.Sprint(i + 1), "name": fmt.Sprintf("item-%03d", i+1)}
	}
	res, err := a.Router.CreatePage(User, mcpui.CreatePageArgs{
		Pane: pane.ID, Slug: "big-table", Title: "Big table",
		Root: ui.ViewNode{Kind: ui.KindTable, Props: map[string]any{
			"columns": []any{map[string]any{"key": "n", "title": "N"}, map[string]any{"key": "name", "title": "Name"}},
			"rows":    rows,
		}},
	})
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	a.Shell.State = a.jumpToPage(a.State(), res.ID)
	d.Keys("enter")
	if a.Mode() != ModePage {
		t.Fatalf("mode = %q, want page", a.Mode())
	}
	id := a.Focus()
	if id == "" || id == views.PageScrollID {
		t.Fatalf("focus = %q, want the table", id)
	}
	return a, d, res.ID, id
}

// Every vertical motion on a canvas table moves the highlighted row and
// keeps it in view; page.canvasRowMotions off scrolls the page as before.
func TestCanvasTableVerticalMotions(t *testing.T) {
	a, d, pageID, id := bigTablePage(t, 200)
	ws := a.canvasWidgetStateFor(pageID, id)
	row := func() int { return ws.row }

	d.Keys("G")
	if row() != 199 {
		t.Fatalf("G: row %d, want 199", row())
	}
	d.Keys("g", "g")
	if row() != 0 {
		t.Fatalf("g g: row %d, want 0", row())
	}
	d.Keys("j", "j", "k")
	if row() != 1 {
		t.Fatalf("j j k: row %d, want 1", row())
	}
	h := a.Shell.State.Layout.Scrolls[views.PageScrollID].ViewH
	if h < 4 {
		t.Fatalf("page view height %d", h)
	}
	d.Keys("ctrl+d")
	if got, want := row(), 1+h/2; got != want {
		t.Fatalf("ctrl+d: row %d, want %d", got, want)
	}
	d.Keys("ctrl+u")
	if row() != 1 {
		t.Fatalf("ctrl+u: row %d, want 1", row())
	}
	d.Keys("ctrl+f")
	if got, want := row(), 1+h-scrollPageOverlap; got != want {
		t.Fatalf("ctrl+f: row %d, want %d", got, want)
	}
	d.Keys("ctrl+b")
	if row() != 1 {
		t.Fatalf("ctrl+b: row %d, want 1", row())
	}
	// The page follows the row: the row's line is inside the view.
	d.Keys("ctrl+d", "ctrl+d", "ctrl+d")
	info := a.Shell.State.Layout.Scrolls[views.PageScrollID]
	line := info.ChildY[id] + 2 + row()
	if off := a.pageScrollOffset(pageID); line < off || line >= off+info.ViewH {
		t.Fatalf("row %d at line %d is outside the view [%d,%d)", row(), line, off, off+info.ViewH)
	}
	// ctrl+e scrolls the page one line and ctrl+y back; the row stays on screen.
	off := a.pageScrollOffset(pageID)
	d.Keys("ctrl+e")
	if got := a.pageScrollOffset(pageID); got != off+1 {
		t.Fatalf("ctrl+e: offset %d, want %d", got, off+1)
	}
	d.Keys("ctrl+y")
	if got := a.pageScrollOffset(pageID); got != off {
		t.Fatalf("ctrl+y: offset %d, want %d", got, off)
	}
}

func TestCanvasRowMotionsSetting(t *testing.T) {
	a, d, pageID, id := bigTablePage(t, 200)
	ws := a.canvasWidgetStateFor(pageID, id)
	a.cfg.userSettings[SetCanvasRowMotions] = false
	a.reloadSettings()
	a.viewMemo.gen++
	d.Keys("ctrl+d")
	if ws.row != 0 {
		t.Fatalf("setting off: ctrl+d moved the row to %d, want it to scroll the page only", ws.row)
	}
	if a.pageScrollOffset(pageID) == 0 {
		t.Fatalf("setting off: ctrl+d did not scroll the page")
	}
}
