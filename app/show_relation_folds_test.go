package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// relationPaneFixture is an index page of lanes, the focus in the right
// pane on a parent lane with three child lanes; it returns the pane's ID
// prefix and the list's ID.
func relationPaneFixture(t *testing.T, settings map[string]any) (*App, *Driver, data.Record, string, string) {
	t.Helper()
	if settings == nil {
		settings = map[string]any{}
	}
	settings[SetOutlineStartCollapsed] = false
	a, d := newRouteApp(t, settings)
	parent := mkRec(t, a, data.KindLane, map[string]any{"title": "Parent lane", "branch": "main"})
	for _, title := range []string{"Child one", "Child two", "Child three"} {
		mkRec(t, a, data.KindLane, map[string]any{"title": title, "parentLane": parent.Ref()})
	}
	list := openIndexPage(t, a, d, data.KindLane)
	a.trees.indexModel(list).Reveal(parent.ID)
	_ = d.Frame()
	d.Keys("enter")
	pane := "index:lane/noun.detail/"
	if !strings.HasPrefix(a.Focus(), pane) {
		t.Fatalf("enter did not move the focus into the pane: %q", a.Focus())
	}
	return a, d, parent, pane, list
}

// walkTo moves the focus down to id with j, as a user does.
func walkTo(t *testing.T, a *App, d *Driver, id string) {
	t.Helper()
	d.Keys("g", "g")
	for i := 0; i < 200 && a.Focus() != id; i++ {
		d.Keys("j")
	}
	if a.Focus() != id {
		t.Fatalf("no row %q to walk to (focus %q)\n%s", id, a.Focus(), d.Frame())
	}
}

const laneChildrenRow = "show.rel.lane.parentLane"

// On the index pane each relation is a row of the field list ("lanes (3)"):
// l unfolds it into its records' cards, h on a card folds it back and puts
// the focus on the row, h on a folded row leaves for the list. The record
// page modal (e) folds the same way. index.paneRelationRows off gives back
// the separate relations section.
func TestIndexPaneRelationRowsFold(t *testing.T) {
	a, d, parent, pane, list := relationPaneFixture(t, nil)
	row := pane + laneChildrenRow
	walkTo(t, a, d, row)
	view := a.View(a.State())
	if text, _ := view.ByID(row).Props["text"].(string); !strings.Contains(text, "▸ lanes (3)") {
		t.Fatalf("relation row reads %q", text)
	}
	if view.ByID(pane+"show.connections") != nil || view.ByID(pane+"show.sec.lane.parentLane") != nil {
		t.Fatal("the pane still draws a separate relations section")
	}

	d.Keys("l")
	view = a.View(a.State())
	cards := view.ByID(row + ".cards")
	if a.Focus() != row || cards == nil || !cards.Border {
		t.Fatalf("l did not unfold the row into its card block (focus %q)\n%s", a.Focus(), d.Frame())
	}
	if text, _ := view.ByID(row).Props["text"].(string); !strings.Contains(text, "▾ lanes (3)") {
		t.Fatalf("unfolded row reads %q", text)
	}
	d.Keys("j")
	card := view.ByID(a.Focus())
	if card == nil || card.Ref == nil || card.Facts["relationCard"] != true {
		t.Fatalf("j did not step onto the first card: %q", a.Focus())
	}
	d.Keys("h")
	if view = a.View(a.State()); a.Focus() != row || view.ByID(row+".cards") != nil {
		t.Fatalf("h on a card did not fold its row back (focus %q)", a.Focus())
	}
	d.Keys("h")
	if a.Focus() != list {
		t.Fatalf("h on a folded row did not leave for the list: %q", a.Focus())
	}

	// The record page modal draws the same rows and folds them the same way.
	d.Keys("enter")
	walkTo(t, a, d, row)
	d.Keys("e")
	if a.Modal() != recordPageModalID {
		t.Fatalf("e did not open the record page modal: %q", a.Modal())
	}
	mrow := recordPagePrefix + laneChildrenRow
	for i := 0; i < 200 && a.Focus() != mrow; i++ {
		d.Keys("j")
	}
	d.Keys("l", "j")
	if view = a.View(a.State()); view.ByID(mrow+".cards") == nil || !strings.HasPrefix(a.Focus(), recordPagePrefix+"show.sec.") {
		t.Fatalf("l, j in the modal: focus %q\n%s", a.Focus(), d.Frame())
	}
	d.Keys("h")
	if view = a.View(a.State()); a.Focus() != mrow || view.ByID(mrow+".cards") != nil {
		t.Fatalf("h on a card in the modal did not fold its row: %q", a.Focus())
	}
	d.Keys("esc")

	setAppSetting(a, SetIndexPaneRelationRows, false)
	view = a.View(a.State())
	if view.ByID(row) != nil || view.ByID(pane+"show.sec.lane.parentLane") == nil {
		t.Fatalf("index.paneRelationRows off did not restore the relations section for %v", parent.Ref())
	}
}

// The index page is the record's edit form: in its pane a text field edits
// in place and saves on enter, a two-state property toggles on space, each
// written to the store at once, no other page or modal opened, and the
// relation rows still drawn.
func TestIndexPaneEditsInPlace(t *testing.T) {
	a, d, parent, pane, _ := relationPaneFixture(t, nil)
	walkTo(t, a, d, pane+"show.prop.branch")
	d.Keys("enter")
	if a.Mode() != ModeFieldEdit || a.Modal() != "" {
		t.Fatalf("enter on a field row: mode %q modal %q", a.Mode(), a.Modal())
	}
	d.Type("-next")
	d.Keys("enter")
	rec, err := a.Store.Get(parent.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if got := data.Text(rec.MergedFields()["branch"]); got != "main-next" || a.Modal() != "" || a.Mode() != ModeNormal {
		t.Fatalf("branch = %q after enter (modal %q, mode %q)", got, a.Modal(), a.Mode())
	}

	walkTo(t, a, d, pane+"show.prop."+data.ColStarStatus)
	d.Keys("space")
	if rec, _ = a.Store.Get(parent.Ref()); !rec.IsStarred() || a.Modal() != "" {
		t.Fatalf("space on the Star row: starred %v, modal %q", rec.IsStarred(), a.Modal())
	}
	view := a.View(a.State())
	if view.ByID(pane+laneChildrenRow) == nil || !strings.HasPrefix(a.Focus(), pane) {
		t.Fatalf("after the edits the pane lost its relation rows or the focus (%q)", a.Focus())
	}
}

// unfoldRelations unfolds every relation row of ref's record page, as l on
// each would.
func unfoldRelations(t *testing.T, a *App, ref core.Ref) {
	t.Helper()
	snap, err := a.Store.LoadShowSnapshot(ref)
	if err != nil {
		t.Fatal(err)
	}
	if a.nav.relationFolds == nil {
		a.nav.relationFolds = map[string]bool{}
	}
	for _, sec := range snap.Sections {
		a.nav.relationFolds[relationFoldKey(ref, sec.Key)] = true
	}
	a.viewMemo.gen++
}
