package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/dbsource"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/table"
	"ofam.dev/ochazuke/widgets/tree"
)

// filterScriptExcused are the registered nouns whose index list the filter
// script cannot run on, each with the reason a reviewer can read.
var filterScriptExcused = map[string]string{
	"action":    "user actions are rows of the user's actions.json; the demo has none (the list filters like every other)",
	"db.column": "served from an opened SQLite file; the demo opens none (TestFilterScriptOnAServedNounList runs the script on db.row)",
	"db.row":    "served from an opened SQLite file; the demo opens none (TestFilterScriptOnAServedNounList runs the script on it)",
	"db.table":  "served from an opened SQLite file; the demo opens none (TestFilterScriptOnAServedNounList runs the script on db.row)",
	"register":  "the session's register bank; the demo yanks nothing (TestRegisterSourceAndWriter lists it; the list filters like every other)",
}

// filterTarget is one list the script runs on: its id, the row the title,
// property, relation and common-filter steps must keep, and a row they
// must drop.
type filterTarget struct {
	listID    string
	hit, miss core.Ref
	title     string // free text that matches hit and not miss
	relation  string // a declared relation clause that keeps hit, "" when the noun declares none
}

// listRows are the rows list id draws: a table's filtered rows, or a tree's
// visible nodes, with their depth.
func listRows(a *App, id string) (refs []core.Ref, depth []int) {
	if tm, ok := a.filterRegistry().Get(id).(*tree.Model); ok {
		for _, r := range tm.Flatten() {
			if r.Node.Ref != nil && !r.Draft {
				refs, depth = append(refs, *r.Node.Ref), append(depth, r.Depth)
			}
		}
		return refs, depth
	}
	if tbl := a.nav.tables[id]; tbl != nil {
		for _, r := range tbl.Filtered() {
			if r.Ref != nil {
				refs, depth = append(refs, *r.Ref), append(depth, 0)
			}
		}
	}
	return refs, depth
}

func visibleRefs(a *App, id string) []core.Ref {
	refs, _ := listRows(a, id)
	return refs
}

// runFilterScript runs the one filter script on a list: open the filter,
// match the title, a property no column draws (id), a relation, toggle the
// common filters (star, pin, mark), keep, cycle the match mode (M), clear.
func runFilterScript(t *testing.T, a *App, d *Driver, ft filterTarget) {
	t.Helper()
	check := func(step string, only bool) {
		t.Helper()
		got := visibleRefs(a, ft.listID)
		ok := slices.Contains(got, ft.hit) && !slices.Contains(got, ft.miss)
		if only {
			ok = len(got) == 1 && got[0] == ft.hit
		}
		if !ok {
			t.Errorf("%s: rows %v, want %s and not %s (query %q)", step, got, data.RefText(ft.hit), data.RefText(ft.miss), a.filterQuery(ft.listID))
		}
	}
	both := func(step string) {
		t.Helper()
		got := visibleRefs(a, ft.listID)
		if !slices.Contains(got, ft.hit) || !slices.Contains(got, ft.miss) {
			t.Errorf("%s: rows %v, want %s and %s (query %q)", step, got, data.RefText(ft.hit), data.RefText(ft.miss), a.filterQuery(ft.listID))
		}
	}
	d.Keys("/")
	if a.Mode() != ModeFilter {
		t.Fatalf("/ did not start a filter (mode %q, focus %q)", a.Mode(), a.Focus())
	}
	// A typed filter narrows the list on enter (filter.previewOnType); / takes
	// the kept filter up again.
	apply := func() { d.Keys("enter", "/") }
	d.Type(ft.title)
	apply()
	check("title", false)
	d.Keys("ctrl+x")
	d.Type(`id="` + ft.hit.ID + `"`)
	apply()
	check("property (id, no column)", true)
	if ft.relation != "" {
		d.Keys("ctrl+x")
		d.Type(ft.relation)
		apply()
		check("relation "+ft.relation, true)
	}
	for _, key := range []string{"alt+s", "alt+p", "alt+m"} {
		d.Keys("ctrl+x", key)
		apply()
		check("common filter "+key, true)
		d.Keys(key)
		apply()
		both("common filter " + key + " toggled off")
	}
	d.Keys("ctrl+x")
	d.Type(ft.title)
	d.Keys("enter")
	if a.Mode() == ModeFilter || a.filterQuery(ft.listID) != ft.title {
		t.Errorf("enter did not keep %q (mode %q, query %q)", ft.title, a.Mode(), a.filterQuery(ft.listID))
	}
	check("kept", false)
	mode := a.filterMode(ft.listID)
	d.Keys("M")
	if a.filterMode(ft.listID) == mode {
		t.Errorf("M left the match mode at %s", mode)
	}
	d.Keys("/", "ctrl+x", "enter")
	both("cleared")
}

// seedFilterTarget picks two rows of kind's index list: two records it
// creates when the list shows them, else two top-level rows it already has
// (a noun whose records are served, such as definitions). It stars, pins and
// marks the first and relates it to the second through the noun's first
// declared relation.
func seedFilterTarget(t *testing.T, a *App, d *Driver, kind string) (filterTarget, bool) {
	t.Helper()
	schema := a.schema(kind)
	titleField := schema.SummaryField
	if titleField == "" {
		titleField = "title"
	}
	ft := filterTarget{title: "zulufilter"}
	if hit, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{titleField: "Zulufilter target"}}, User); err == nil {
		if miss, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{titleField: "Other row"}}, User); err == nil {
			ft.hit, ft.miss = hit.Ref(), miss.Ref()
		}
	}
	if _, src := a.recordSourceFor(kind); src != nil {
		// A served noun's records come from its source through a background
		// read; fill the read cache the way that read does.
		src.Revision(kind)
		if recs, err := src.Records(context.Background(), kind); err == nil {
			a.ext.readCache.Put(kind, recs, len(recs))
		}
	}
	ft.listID = openIndexPage(t, a, d, kind)
	refs, depth := listRows(a, ft.listID)
	if !slices.Contains(refs, ft.hit) || !slices.Contains(refs, ft.miss) {
		var top []core.Ref
		for i, r := range refs {
			if depth[i] == 0 {
				top = append(top, r)
			}
		}
		if len(top) < 2 {
			return ft, false
		}
		ft.hit, ft.miss = top[0], top[len(top)-1]
		ft.title = `"` + rowTitle(a, ft.listID, ft.hit, ft.miss) + `"`
	}
	for _, mark := range []func(core.Ref, core.Actor) error{
		func(r core.Ref, u core.Actor) error { _, _, err := a.Store.Star(r, u); return err },
		func(r core.Ref, u core.Actor) error { _, err := a.Store.Pin(r, u); return err },
		func(r core.Ref, u core.Actor) error { _, err := a.Store.Mark(r, u); return err },
	} {
		if err := mark(ft.hit, User); err != nil {
			t.Fatalf("mark %s: %v", data.RefText(ft.hit), err)
		}
	}
	if len(schema.Relations) > 0 {
		r := schema.Relations[0]
		in := data.RelateInput{From: ft.hit, Kind: r.Kind, To: ft.miss}
		if r.Direction == "incoming" {
			in.From, in.To = ft.miss, ft.hit
		}
		if _, _, err := a.Store.Relate(in, User); err != nil {
			t.Fatalf("relate: %v", err)
		}
		ft.relation = r.Kind + `:"` + data.RefText(ft.miss) + `"`
	}
	d.Send(wakeMsg())
	if a.Focus() != ft.listID {
		a.Shell.State = withFocus(a.State(), ft.listID)
	}
	return ft, true
}

// rowTitle is the first text hit's row draws that miss's row does not: its
// tree label, or a table cell.
func rowTitle(a *App, id string, hit, miss core.Ref) string {
	if tm, ok := a.filterRegistry().Get(id).(*tree.Model); ok {
		for _, r := range tm.Flatten() {
			if r.Node.Ref != nil && *r.Node.Ref == hit {
				return strings.TrimSpace(r.Node.Label)
			}
		}
	}
	tbl := a.nav.tables[id]
	if tbl == nil {
		return hit.ID
	}
	cells := map[core.Ref]map[string]any{}
	for _, r := range tbl.Rows {
		if r.Ref != nil {
			cells[*r.Ref] = r.Cells
		}
	}
	for _, c := range tbl.Columns {
		text := strings.TrimSpace(table.Text(cells[hit][c.Key]))
		if len([]rune(text)) > 2 && !strings.Contains(strings.ToLower(table.Text(cells[miss][c.Key])), strings.ToLower(text)) {
			return text
		}
	}
	return hit.ID
}

// Every registered noun's index list runs the same filter script with the
// same keys; a noun the script cannot run on must be listed with its reason.
// A user noun from schemas.json is among them.
func TestFilterScriptOnEveryNounList(t *testing.T) {
	a, _ := demo(t)
	declareContractNoun(t, a)
	var kinds []string
	for _, s := range a.Store.Registry().List() {
		kinds = append(kinds, s.Kind)
	}
	slices.Sort(kinds)
	ran := 0
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			a, d := demo(t)
			declareContractNoun(t, a)
			ft, ok := seedFilterTarget(t, a, d, kind)
			reason, listed := filterScriptExcused[kind]
			switch {
			case !ok && !listed:
				t.Fatalf("%s's list has fewer than two rows the script can use: list it in filterScriptExcused with the reason", kind)
			case !ok:
				return
			case listed:
				t.Errorf("%s is listed as excused (%s) but the script can run: drop the entry", kind, reason)
			}
			ran++
			runFilterScript(t, a, d, ft)
		})
	}
	if ran < 3 {
		t.Fatalf("the script ran on %d noun lists", ran)
	}
}

// A served noun's list (rows of an opened SQLite file) runs the same script:
// its records are not in the store, yet star, pin and mark apply to them.
func TestFilterScriptOnAServedNounList(t *testing.T) {
	a, d, _, _ := explorerFixture(t, 12)
	id := openIndexPage(t, a, d, dbsource.KindRow)
	rows := visibleRefs(a, id)
	if len(rows) < 7 {
		t.Fatalf("served list has %d rows", len(rows))
	}
	hit, miss := rows[6], rows[1]
	if _, _, err := a.Store.Star(hit, User); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.Pin(hit, User); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.Mark(hit, User); err != nil {
		t.Fatal(err)
	}
	d.Send(wakeMsg())
	runFilterScript(t, a, d, filterTarget{listID: id, hit: hit, miss: miss, title: `"` + rowTitle(a, id, hit, miss) + `"`})
}

// The archive common filter, on a list that follows the archived toggle
// (the outline): A brings archived records in, alt+a in the filter narrows
// to them, alt+a again takes the clause out. (A noun's index page lists
// active records and archived:<kind> archived ones; noun_index.json routes.)
func TestFilterArchivedCommonFilter(t *testing.T) {
	a, d := demo(t)
	root := mkRec(t, a, data.KindTask, map[string]any{"title": "Archive Root"})
	kept := mkRec(t, a, data.KindTask, map[string]any{"title": "Kept leaf", "parent": root.Ref()})
	gone := mkRec(t, a, data.KindTask, map[string]any{"title": "Gone leaf", "parent": root.Ref()})
	if _, _, err := a.Store.Archive(gone.Ref(), User); err != nil {
		t.Fatal(err)
	}
	openIndexPage(t, a, d, data.KindTask)
	d.Keys("T", "A")
	tm := a.trees.outlineModel()
	revealTreeRecord(tm, gone.ID)
	shown := func() []core.Ref {
		var out []core.Ref
		for _, r := range tm.Flatten() {
			if r.Node.Ref != nil {
				out = append(out, *r.Node.Ref)
			}
		}
		return out
	}
	if !slices.Contains(shown(), gone.Ref()) {
		t.Fatalf("A did not bring the archived task into the outline: %v (status %q)", shown(), a.Status())
	}
	d.Keys("/", "alt+a", "enter")
	if got := shown(); !slices.Contains(got, gone.Ref()) || slices.Contains(got, kept.Ref()) {
		t.Fatalf("alt+a shows %v, want the archived task without the active one (query %q)", got, tm.FilterQuery())
	}
	d.Keys("/", "alt+a", "enter")
	if got := shown(); !slices.Contains(got, kept.Ref()) {
		t.Fatalf("alt+a again did not take the archive clause out: %v (query %q)", got, tm.FilterQuery())
	}
}

// The index:{kind} table follows A (its route no longer pins active): it
// opens on active records, A brings the archived ones in, and alt+a in the
// filter line narrows to them.
func TestFilterArchivedIndexTable(t *testing.T) {
	a, d := demo(t)
	mkRec(t, a, data.KindNote, map[string]any{"title": "Zz kept note"})
	gone := mkRec(t, a, data.KindNote, map[string]any{"title": "Zz gone note"})
	if _, _, err := a.Store.Archive(gone.Ref(), User); err != nil {
		t.Fatal(err)
	}
	id := openIndexPage(t, a, d, data.KindNote)
	rows := func() string {
		d.Frame()
		var out []string
		for _, r := range a.nav.tables[id].Filtered() {
			if title := data.Text(r.Cells["title"]); strings.HasPrefix(title, "Zz ") {
				out = append(out, title)
			}
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	if got := rows(); got != "Zz kept note" {
		t.Fatalf("index opens on %q, want active records only", got)
	}
	d.Keys("A")
	if got := rows(); got != "Zz gone note,Zz kept note" {
		t.Fatalf("A shows %q, want the archived note too", got)
	}
	d.Keys("/", "alt+a", "enter")
	if got := rows(); got != "Zz gone note" {
		t.Fatalf("alt+a shows %q, want only the archived note", got)
	}
}
