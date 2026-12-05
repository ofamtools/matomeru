package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/dbsource"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// explorerFixture opens a temp SQLite file with an items table of n rows
// through the database explorer and returns the app, its driver, the
// database record and the items table's id. It never touches the owner's
// data: the app is the demo app on a temp store, the file is in t.TempDir.
func explorerFixture(t *testing.T, n int) (*App, *Driver, *data.Record, string) {
	t.Helper()
	a, d := demoLegacy(t)
	path := filepath.Join(t.TempDir(), "explore.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, title TEXT)`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		if _, err := db.Exec(`INSERT INTO items (title) VALUES (?)`, fmt.Sprintf("item-%03d", i)); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	src := &dbsource.Source{Store: a.Store, Settings: a.databaseSettings}
	ro := true
	rec, _, err := src.Open(path, &ro, time.Now(), User)
	if err != nil {
		t.Fatal(err)
	}
	fillServedCache(t, a, src)
	return a, d, rec, dbsource.TableID(rec.ID, "items")
}

// fillServedCache reads the served tables, columns and rows into the app's
// read cache, as the background read an index or record page starts does.
func fillServedCache(t *testing.T, a *App, src *dbsource.Source) {
	t.Helper()
	for _, kind := range []string{dbsource.KindTable, dbsource.KindColumn, dbsource.KindRow} {
		recs, err := src.Records(context.Background(), kind)
		if err != nil {
			t.Fatal(err)
		}
		a.ext.readCache.Put(kind, recs, len(recs))
	}
	a.refreshStoreRev() // a write by the verb's CLI process is seen at once
	a.viewMemo.gen++
}

// queryResultPage runs SELECT * FROM items on the fixture and opens its
// result page (a ui.page whose root is a table) in page mode.
func queryResultPage(t *testing.T, a *App, d *Driver, dbRec *data.Record) string {
	t.Helper()
	q, _, err := a.Store.Create(data.CreateInput{Kind: dbsource.KindQuery, Fields: map[string]any{
		"name": "all items", "database": map[string]any{"kind": dbsource.KindDatabase, "id": dbRec.ID}, "sql": "SELECT * FROM items",
	}}, User)
	if err != nil {
		t.Fatal(err)
	}
	src := &dbsource.Source{Store: a.Store, Settings: a.databaseSettings}
	run, err := src.RunQuery(context.Background(), q.ID, time.Now(), User)
	if err != nil || run.Page == nil {
		t.Fatalf("RunQuery: %v page=%v", err, run.Page)
	}
	// RunQuery's page has no pane; show the same root on a pane's site, as
	// an agent's ui.page is.
	pane, ok := a.SelectedPane()
	if !ok {
		t.Fatal("expected selected pane")
	}
	raw, err := json.Marshal(run.Page.Fields["root"])
	if err != nil {
		t.Fatal(err)
	}
	var root ui.ViewNode
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	res, err := a.Router.CreatePage(User, mcpui.CreatePageArgs{Pane: pane.ID, Slug: "query-result", Title: run.Page.Text("title"), Root: root})
	if err != nil {
		t.Fatal(err)
	}
	a.Shell.State = a.jumpToPage(a.State(), res.ID)
	d.Keys("enter")
	if a.Mode() != ModePage {
		t.Fatalf("mode = %q, want page", a.Mode())
	}
	return res.ID
}

// The db.query result page: the database explorer's query page follows the
// same row motions as any ui.page table, and / narrows its rows.
func TestQueryResultPageMotionsAndFilter(t *testing.T) {
	a, d, dbRec, _ := explorerFixture(t, 130)
	pageID := queryResultPage(t, a, d, dbRec)
	id := a.Focus()
	if id == "" || id == views.PageScrollID {
		t.Fatalf("focus = %q, want the result table", id)
	}
	ws := a.canvasWidgetStateFor(pageID, id)
	t.Logf("before ctrl+d (row %d):\n%s", ws.row, d.Frame())
	d.Keys("ctrl+d")
	if ws.row == 0 {
		t.Fatalf("ctrl+d did not move the row")
	}
	t.Logf("after ctrl+d (row %d):\n%s", ws.row, d.Frame())
	d.Keys("G")
	if ws.row != 129 {
		t.Fatalf("G: row %d, want 129", ws.row)
	}
	d.Keys("g", "g")
	if ws.row != 0 {
		t.Fatalf("g g: row %d, want 0", ws.row)
	}

	d.Keys("/")
	if a.Mode() != ModeFilter {
		t.Fatalf("/: mode %q, want the filter bar", a.Mode())
	}
	d.Type("item-07")
	d.Keys("enter") // a typed filter narrows the list on enter
	frame := d.Frame()
	t.Logf("after / item-07:\n%s", frame)
	if !strings.Contains(frame, "item-070") || strings.Contains(frame, "item-001") || strings.Contains(frame, "item-130") {
		t.Fatalf("/ item-07 did not narrow the result rows:\n%s", frame)
	}
}

// The table's record page: / narrows a section that lists rows, and M cycles
// the match mode.
func TestRecordPageSectionFilter(t *testing.T) {
	a, d, _, tid := explorerFixture(t, 30)
	setAppSetting(a, SetIndexPaneRelationRows, false) // the Rows section, not a relation row
	ref := core.Ref{Kind: dbsource.KindTable, ID: tid}
	a.Shell.State = a.openRecordPage(a.State(), ref, "")
	if a.Modal() != recordPageModalID {
		t.Fatalf("modal = %q", a.Modal())
	}
	// Focus a row of the Rows section.
	onRow := func() bool {
		root := a.View(a.State())
		n := root.Find(a.Focus())
		return n != nil && n.Ref != nil && n.Ref.Kind == dbsource.KindRow
	}
	for i := 0; i < 80 && !onRow(); i++ {
		d.Keys("j")
	}
	if !onRow() {
		t.Fatalf("no row of the Rows section reached; focus %q\n%s", a.Focus(), d.Frame())
	}
	// section counts the db.row rows the page draws.
	section := func() int {
		root := a.View(a.State())
		n := 0
		var walk func(v *ui.ViewNode)
		walk = func(v *ui.ViewNode) {
			if v.Ref != nil && v.Ref.Kind == dbsource.KindRow {
				n++
			}
			for i := range v.Children {
				walk(&v.Children[i])
			}
		}
		walk(&root)
		return n
	}
	all := section()
	d.Keys("/")
	if a.Mode() != ModeFilter {
		t.Fatalf("/ on the record page: mode %q, want the filter bar", a.Mode())
	}
	d.Type("2")
	t.Logf("record page, Rows section narrowed by /2:\n%s", d.Frame())
	if got := section(); got < 1 || got >= all {
		t.Fatalf("/2 left %d of %d rows in the Rows section", got, all)
	}
	d.Keys("esc") // cancels the filter and restores the section
	if got := section(); got != all {
		t.Fatalf("esc left %d of %d rows", got, all)
	}
}
