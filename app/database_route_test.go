package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/dbsource"
	"ofam.dev/ochazuke/core"
)

// runFixtureQuery makes a db.query on the fixture database and runs it as
// `mtm db.query run` does (db.query.run execs that CLI, which calls
// Source.RunQuery), returning its result page.
func runFixtureQuery(t *testing.T, a *App, dbRec *data.Record) *data.Record {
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
	return run.Page
}

// A person following a query's result page (record.open on its resultPage,
// route.open) lands on the page record's Show page: the page has no pane, so
// the default route page.site is skipped. The result table is drawn in its
// Root region, and / narrows it as it does on a pane's canvas.
func TestQueryResultShowPageFilter(t *testing.T) {
	a, d, dbRec, _ := explorerFixture(t, 130)
	page := runFixtureQuery(t, a, dbRec)
	sendRouteOpen(d, map[string]any{"ref": data.RefText(page.Ref())})
	if !strings.Contains(a.Status(), "→ Show page") || a.Mode() != ModeNormal {
		t.Fatalf("landed with status %q in mode %q, want the Show page", a.Status(), a.Mode())
	}
	for i := 0; i < 80 && !strings.HasSuffix(a.Focus(), "/result"); i++ {
		d.Keys("j") // the table is the 25th focusable of the page
	}
	if !strings.HasSuffix(a.Focus(), "/result") {
		t.Fatalf("the result table was not reached; focus %q", a.Focus())
	}
	d.Keys("/")
	if a.Mode() != ModeFilter {
		t.Fatalf("/ on the result table: mode %q, want the filter bar", a.Mode())
	}
	d.Type("item-07")
	frame := d.Frame()
	if !strings.Contains(frame, "item-070") || !strings.Contains(frame, "item-079") || strings.Contains(frame, "item-001") || strings.Contains(frame, "item-130") {
		t.Fatalf("/ item-07 did not narrow the result rows:\n%s", frame)
	}
}

// Known gap, needs the trait contract (U2) and the motion dispatch registry
// (U4): a table drawn in a Show page body has no row cursor, so j, ctrl+d, G
// and g g move the focus between the page's rows instead of the table's rows.
func TestQueryResultShowPageRowMotions(t *testing.T) {
	t.Skip("known gap: row motions for a table in a Show body need U2 (kind default traits, Navigable) and U4 (App.motion dispatch by registry); see the lane report")
}

// show.sectionFilter on lets / filter the relation section the focus is in on
// a record page; off leaves the section without the filter trait.
func TestShowSectionFilterSetting(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("sectionFilter=%v", on), func(t *testing.T) {
			a, d, _, tid := explorerFixture(t, 30)
			a.cfg.userSettings[SetShowSectionFilter] = on
			a.reloadSettings()
			ref := core.Ref{Kind: dbsource.KindTable, ID: tid}
			if err := a.ensureShadow(ref); err != nil {
				t.Fatal(err)
			}
			a.Shell.State = a.openRecordPage(a.State(), ref, "")
			onRow := func() bool {
				root := a.View(a.State())
				n := root.Find(a.Focus())
				return n != nil && n.Ref != nil && n.Ref.Kind == dbsource.KindRow
			}
			for i := 0; i < 80 && !onRow(); i++ {
				d.Keys("j")
			}
			if !onRow() {
				t.Fatalf("no row reached; focus %q", a.Focus())
			}
			d.Keys("/")
			if got := a.Mode() == ModeFilter; got != on {
				t.Fatalf("sectionFilter=%v: / opened the filter bar = %v (mode %q)", on, got, a.Mode())
			}
		})
	}
}
