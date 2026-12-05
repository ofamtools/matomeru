package app

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// The Explorer's settings (defaults/settings/explorer.json, ui.json).
const (
	setExplorerDetail      = "explorer.detail"
	setExplorerNounsWidth  = "explorer.nounsWidth"
	setExplorerNounsHeight = "explorer.nounsHeight"
	setExplorerStackBelow  = "explorer.stackBelow"
	setIndexListWidth      = "index.listWidth"
)

const widgetsIndex = "index:user.widget"

// explorerAt opens the Explorer (g n) at width x height with the cursor of
// its nouns list on Widgets, the fixture's user noun.
func explorerAt(t *testing.T, w, h int, settings map[string]any, filter ...string) (*App, *Driver) {
	t.Helper()
	all := map[string]any{SetExplorerGnOpens: "regions"}
	for k, v := range settings {
		all[k] = v
	}
	a, d := nounsPageFixture(t, all)
	d.Send(resize(w, h))
	d.Keys("g", "n")
	settleNouns(a)
	settleNouns(a)
	if a.Space() != "explorer" {
		t.Fatalf("g n opened %q, modal %q, status %q", a.Space(), a.Modal(), a.Status())
	}
	d.Keys("/")
	filter = append(filter, "widgets")
	d.Type(filter[0])
	d.Keys("enter")
	settleNouns(a)
	return a, d
}

// g n opens the three-region Explorer: moving in the nouns list re-targets
// the records region; enter (and l) move in, the records region's cursor
// moves the record region, h goes back; nothing is written by moving.
func TestExplorerRegionsFollowEachOther(t *testing.T) {
	a, d := explorerAt(t, 160, 45, nil)
	rev := a.storeRev()
	if frame := d.Frame(); !strings.Contains(frame, "Explorer › Widgets") || !strings.Contains(frame, "Gear") {
		t.Fatalf("the records region does not follow the nouns list:\n%s", frame)
	}
	d.Keys("enter")
	if a.Space() != "explorer" || a.Focus() != widgetsIndex+"/noun.table" {
		t.Fatalf("enter on a noun: on %q focus %q", a.Space(), a.Focus())
	}
	d.Keys("j")
	settleNouns(a)
	title := a.title(*focusedTableRef(t, a, widgetsIndex+"/noun.table"))
	if frame := d.Frame(); !strings.Contains(frame, "Explorer › Widgets") || strings.Count(frame, title) < 2 {
		t.Fatalf("the record region does not follow the records (%q):\n%s", title, frame)
	}
	d.Keys("l")
	if !strings.HasPrefix(a.Focus(), widgetsIndex+"/noun.detail/") {
		t.Fatalf("l from the records: focus %q", a.Focus())
	}
	if trail := ui.TrailLabels(ui.TrailAt(a.View(a.State()), a.Focus())); strings.Join(trail, " › ") != "Explorer › Widgets › "+title {
		t.Errorf("trail in the record region: %v", trail)
	}
	d.Keys("h", "h")
	if a.Focus() != "explorer/nouns.table" || a.Space() != "explorer" {
		t.Fatalf("h h back: on %q focus %q", a.Space(), a.Focus())
	}
	d.Keys("k", "j", "k")
	settleNouns(a)
	if got := a.storeRev(); got != rev {
		t.Errorf("moving the cursors wrote to the store: revision %d → %d", rev, got)
	}
}

func focusedTableRef(t *testing.T, a *App, id string) *core.Ref {
	t.Helper()
	tbl := a.nav.tables[id]
	if tbl == nil {
		t.Fatalf("no table %q", id)
	}
	row, ok := tbl.FocusedRow()
	if !ok || row.Ref == nil {
		t.Fatalf("table %q has no focused record", id)
	}
	return row.Ref
}

// regionOutcome is what a key script leaves that a person sees: the modal,
// the mode, the focus (the same node IDs in both places), whether the page
// stays, the index's query, layout and focused record, the starred records
// of kind and the status line.
func regionOutcome(a *App, home, kind string) string {
	space := a.Space()
	if space == home {
		space = "home"
	} else if strings.HasPrefix(space, "showtab.") {
		space = "showtab"
	}
	starred := 0
	res, _ := a.Store.Query(data.Query{Kind: kind})
	for _, r := range res.Items {
		if r.StarStatus == data.StarStarred {
			starred++
		}
	}
	id := "index:" + kind + "/noun.table"
	query, focused := "", ""
	if tbl := a.nav.tables[id]; tbl != nil {
		query = tbl.Query
		if row, ok := tbl.FocusedRow(); ok {
			if row.Ref != nil {
				focused = a.title(*row.Ref)
			}
		}
	}
	return fmt.Sprintf("modal=%q mode=%q focus=%q space=%s query=%q tree=%t record=%q starred=%d status=%q",
		a.Modal(), a.Mode(), a.Focus(), space, query, a.tableShowsTree(id, kind), focused, starred, a.Status())
}

// Every key of a noun index and its record page does the same in the
// Explorer's regions: the regions are the same page definition. A flat noun
// (Widgets) and a tree (Tasks).
func TestExplorerRegionKeysMatchTheirPages(t *testing.T) {
	scripts := map[string][]string{
		"star":          {"*"},
		"filter":        {"/", "C", "o", "g", "enter"},
		"column picker": {"g", ","},
		"add property":  {"+"},
		"edit property": {"l", "j", "enter"},
		"own tab":       {"j", "g", "@", "S", "h", "o", "w", "enter"},
		"move":          {"j", "j", "k"},
		"tree or table": {"g", "t"},
	}
	for _, noun := range []struct{ kind, filter string }{{"user.widget", "widgets"}, {data.KindTask, "tasks"}} {
		home := "index:" + noun.kind
		for name, keys := range scripts {
			a, d := nounsPageFixture(t, nil)
			d.Send(resize(160, 45))
			sendRouteOpen(d, map[string]any{"route": "nouns"}) // the nouns are read once a page lists them
			settleNouns(a)
			settleNouns(a)
			sendRouteOpen(d, map[string]any{"ref": "noun:" + noun.kind})
			settleNouns(a)
			if a.Space() != home {
				t.Fatalf("%s: standalone page is %q", name, a.Space())
			}
			a.status = ""
			d.Keys(keys...)
			settleNouns(a)
			want := regionOutcome(a, home, noun.kind)

			a, d = explorerAt(t, 160, 45, nil, noun.filter)
			d.Keys("enter")
			a.status = ""
			d.Keys(keys...)
			settleNouns(a)
			if got := regionOutcome(a, "explorer", noun.kind); got != want {
				t.Errorf("%s %s: in the Explorer\n  %s\non its page\n  %s", noun.kind, name, got, want)
			}
		}
	}
}

// explorer.detail: records composes the noun's records index (three
// regions); show composes the noun's own Show page (two regions).
func TestExplorerDetailSetting(t *testing.T) {
	for value, want := range map[string]string{"records": widgetsIndex + "/noun.table", "show": "explorer/records/"} {
		a, _ := explorerAt(t, 160, 45, map[string]any{setExplorerDetail: value})
		var ids []string
		for _, n := range ui.Focusables(a.View(a.State()), nil) {
			ids = append(ids, n.ID)
		}
		if !strings.Contains(strings.Join(ids, " "), want) {
			t.Errorf("explorer.detail=%s: no %q among %v", value, want, ids)
		}
	}
}

// explorer.nounsWidth and index.listWidth set the regions' widths.
func TestExplorerWidthSettings(t *testing.T) {
	a, _ := explorerAt(t, 160, 45, map[string]any{setExplorerNounsWidth: 30, setIndexListWidth: 40})
	view := a.View(a.State())
	if got := view.ByID("explorer/regions").Ratio; got != 0.3 {
		t.Errorf("explorer.nounsWidth 30: ratio %v", got)
	}
	if got := view.ByID(widgetsIndex + "/noun.split").Ratio; got != 0.4 {
		t.Errorf("index.listWidth 40: ratio %v", got)
	}
}

// explorer.stackBelow: under that width the nouns region goes above the
// others, explorer.nounsHeight of the height; 0 keeps the regions side by
// side.
func TestExplorerStackBelowSetting(t *testing.T) {
	for below, want := range map[int]string{90: "vertical", 0: ""} {
		a, d := explorerAt(t, 80, 30, map[string]any{setExplorerStackBelow: below, setExplorerNounsHeight: 50})
		d.Send(resize(80, 30))
		view := a.View(a.State())
		regions := view.ByID("explorer/regions")
		if got, _ := regions.Props["axis"].(string); got != want {
			t.Errorf("explorer.stackBelow=%d at 80 columns: axis %q, want %q", below, got, want)
		}
		if want != "" && regions.Ratio != 0.5 {
			t.Errorf("explorer.nounsHeight 50 while stacked: ratio %v", regions.Ratio)
		}
	}
}
