package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/dbsource"
)

// shellRuns lists the commands of the run records the app has made (an
// app with no live Runner records each catalog exec as a queued run).
func shellRuns(t *testing.T, a *App) []string {
	t.Helper()
	res, err := a.Store.Query(data.Query{Kind: data.KindRun})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range res.Items {
		out = append(out, r.Text("command"))
	}
	return out
}

func lastRunHas(t *testing.T, a *App, parts ...string) bool {
	t.Helper()
	for _, c := range shellRuns(t, a) {
		ok := true
		for _, p := range parts {
			ok = ok && strings.Contains(c, p)
		}
		if ok {
			return true
		}
	}
	return false
}

// In a table's rows list the window edge is not the end: G, ctrl+f and j at
// the last loaded row run the table's window verbs (db.table.page_next
// sliding), and database.motionsCrossWindows off keeps them inside the window.
func TestRowsIndexMotionsCrossWindows(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("crossWindows=%v", on), func(t *testing.T) {
			a, d, _, tid := explorerFixture(t, 130)
			a.cfg.userSettings["database.motionsCrossWindows"] = on
			a.reloadSettings()
			a.Shell.State = a.openKindIndex(a.State(), dbsource.KindRow, routeSchemeIndex)
			d.Keys("G") // the window's last row (item-050)
			root := a.View(a.State())
			focus := root.Find(a.Focus())
			t.Logf("focus %q facts %v\n%s", a.Focus(), focus.Facts, d.Frame())
			if !strings.Contains(d.Frame(), "item-050") {
				t.Fatalf("G did not reach the window's last row:\n%s", d.Frame())
			}
			before := len(shellRuns(t, a))
			for _, key := range []string{"j", "ctrl+f", "G"} {
				d.Keys(key)
			}
			if got := len(shellRuns(t, a)) - before; (got != 0) != on {
				t.Fatalf("crossWindows=%v: %d window runs after j, ctrl+f, G (%v)", on, got, shellRuns(t, a))
			}
			if on {
				for _, want := range []string{"--slide=1p", "--slide=end"} {
					if !lastRunHas(t, a, "page "+tid+"/", want) {
						t.Errorf("no window run with %s in %v", want, shellRuns(t, a))
					}
				}
				// The run (and its toast) names the table, not a blank.
				res, err := a.Store.Query(data.Query{Kind: data.KindRun})
				if err != nil {
					t.Fatal(err)
				}
				named := false
				for _, r := range res.Items {
					named = named || strings.Contains(r.Text("title"), "next rows items")
				}
				if !named {
					t.Errorf("no window run titled with the table name")
				}
			}
		})
	}
}

// The window verbs the keys run, as the CLI runs them: G then reaches the
// table's true last row and g g its first, across windows.
func TestRowsWindowSlidesToTrueEdges(t *testing.T) {
	a, d, _, tid := explorerFixture(t, 130)
	src := &dbsource.Source{Store: a.Store, Settings: a.databaseSettings}
	a.Shell.State = a.openKindIndex(a.State(), dbsource.KindRow, routeSchemeIndex)
	_ = d.Frame() // the table lays out before its first motion
	focused := func() string {
		tbl := a.nav.tables[a.Focus()]
		if tbl == nil {
			t.Fatalf("focus %q is not a table", a.Focus())
		}
		row, _ := tbl.FocusedRow()
		return row.ID
	}
	// served is the first and last row key of the window the source serves now.
	served := func() (string, string) {
		recs, err := src.Records(context.Background(), dbsource.KindRow)
		if err != nil || len(recs) == 0 {
			t.Fatalf("rows: %v %v", recs, err)
		}
		return recs[0].Text(dbsource.FieldRowKey), recs[len(recs)-1].Text(dbsource.FieldRowKey)
	}
	d.Keys("G") // the loaded window's last row; the next G runs the window verb
	if got := focused(); !strings.HasSuffix(got, "/50") {
		t.Fatalf("G: on %q, want the window's last row (50)", got)
	}
	d.Keys("G")
	if !lastRunHas(t, a, "page "+tid, "--slide=end") {
		t.Fatalf("G at the window's last row ran no slide to the end: %v", shellRuns(t, a))
	}
	// What that run does (the CLI): the window becomes the table's last 50
	// rows, so the cursor, still on the window's last place, is on row 130.
	if _, err := src.SlideTable(tid, "end", User); err != nil {
		t.Fatal(err)
	}
	if first, last := served(); first != "81" || last != "130" {
		t.Fatalf("after the slide to the end the window is %s..%s, want 81..130", first, last)
	}
	settle(a, d)
	if got := focused(); !strings.HasSuffix(got, "/130") {
		t.Fatalf("after the slide to the end the cursor is on %q, want the true last row (130)", got)
	}
	d.Keys("g", "g") // the window's first row; the next g g runs the window verb
	if got := focused(); !strings.HasSuffix(got, "/81") {
		t.Fatalf("g g: on %q, want the window's first row (81)", got)
	}
	d.Keys("g", "g")
	if !lastRunHas(t, a, "page "+tid, "--slide=start") {
		t.Fatalf("g g at the window's first row ran no slide to the start: %v", shellRuns(t, a))
	}
	if _, err := src.SlideTable(tid, "start", User); err != nil {
		t.Fatal(err)
	}
	if first, last := served(); first != "1" || last != "50" {
		t.Fatalf("after the slide to the start the window is %s..%s, want 1..50", first, last)
	}
	settle(a, d)
	if got := focused(); !strings.HasSuffix(got, "/1") {
		t.Fatalf("after the slide to the start the cursor is on %q, want the true first row (1)", got)
	}
}

// settle drives by hand what the live app does after a verb's CLI wrote the
// table's window: the frame sees the rows source's revision move and starts
// its background read, and the next messages deliver the rows and redraw.
func settle(a *App, d *Driver) {
	a.refreshStoreRev()
	for i := 0; i < 2; i++ {
		a.viewMemo.gen++
		_ = d.Frame()
		a.WaitBackground()
		a.Shell.Update(wakeMsg())
	}
	_ = d.Frame()
}
