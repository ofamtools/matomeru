package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

func newRouteApp(t *testing.T, settings map[string]any) (*App, *Driver) {
	t.Helper()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	return newClockedApp(t, &now, settings)
}

func routeTestRecord(t *testing.T, a *App, kind string, archived bool) core.Ref {
	t.Helper()
	rec, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{"title": "route subject " + kind}}, User)
	if err != nil {
		t.Fatal(err)
	}
	if archived {
		if _, _, err := a.Store.Archive(rec.Ref(), User); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Ref()
}

func sendRouteOpen(d *Driver, args map[string]any) {
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdRouteOpen, Args: args, Source: "test", Actor: User}})
}

// @ with no route set opens the Show page and says so.
func TestRouteOpenDefaultIsShow(t *testing.T) {
	a, d := newRouteApp(t, nil)
	ref := routeTestRecord(t, a, data.KindNote, false)
	sendRouteOpen(d, map[string]any{"ref": "mtm://" + ref.Kind + "/" + ref.ID})
	if got := a.currentJump(a.State()).ref; got != ref {
		t.Fatalf("showing %v, want %v (status %q)", got, ref, a.Status())
	}
	if !strings.Contains(a.Status(), "→ Show page") {
		t.Errorf("status = %q", a.Status())
	}
}

// A pane with no project falls back from pane.portal to pane.live: attached
// on the Panes screen.
func TestRouteOpenPaneWithoutProjectAttachesOnPanes(t *testing.T) {
	a, d := newRouteApp(t, nil)
	ref := routeTestRecord(t, a, data.KindPane, false)
	a.Shell.State = a.openSpace(a.State(), SpaceProjects)
	sendRouteOpen(d, map[string]any{"ref": data.RefText(ref)})
	if s := a.State(); s.ActivePage != SpacePanes || s.ActiveFrame().Mode != ModeTerminal || !strings.Contains(a.Status(), "Panes › Live terminal") {
		t.Fatalf("page %q mode %q status %q", s.ActivePage, s.ActiveFrame().Mode, a.Status())
	}
}

// g @ lists every route for the kind, marks the default and the guards, and
// choosing a guard-failing route runs its fallback chain and explains it.
func TestRoutePickListsEveryRouteAndFallsBack(t *testing.T) {
	a, d := newRouteApp(t, nil)
	ref := routeTestRecord(t, a, data.KindNote, false)
	sendRouteOpen(d, map[string]any{"ref": data.RefText(ref), "pick": routePickRoutes})
	if a.Modal() != routesModalID {
		t.Fatalf("modal = %q", a.Modal())
	}
	frame := d.Frame()
	for _, want := range []string{"Show page", "Index", "Archived", "default", "⊘ facts.archived", "builtin"} {
		if !strings.Contains(frame, want) {
			t.Errorf("picker misses %q:\n%s", want, frame)
		}
	}
	d.Keys("esc", "esc")
	a.Shell.State = a.jumpRoute(a.State(), ref, "*.archived")
	if !strings.Contains(a.Status(), "→ Index") || !strings.Contains(a.Status(), "skipped archived (needs facts.archived)") {
		t.Errorf("status = %q", a.Status())
	}
}

// nouns.pick and route.open {pick: kinds} both open the noun picker.
func TestRouteOpenKindsIsNounsPick(t *testing.T) {
	a, d := newRouteApp(t, nil)
	sendRouteOpen(d, map[string]any{"pick": routePickKinds})
	if a.Modal() != "nouns" {
		t.Fatalf("modal = %q", a.Modal())
	}
}

// routes.default.<kind> beats the built-in default.
func TestRouteDefaultSetting(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{setRoutesDefaultPrefix + data.KindPane: "show"})
	ref := routeTestRecord(t, a, data.KindPane, false)
	sendRouteOpen(d, map[string]any{"ref": data.RefText(ref)})
	if got := a.currentJump(a.State()).ref; got != ref || !strings.Contains(a.Status(), "→ Show page") {
		t.Fatalf("showing %v, status %q", got, a.Status())
	}
}

func TestRouteJumpStatusLineSetting(t *testing.T) {
	for _, on := range []bool{true, false} {
		a, d := newRouteApp(t, map[string]any{SetRoutesJumpStatusLine: on})
		ref := routeTestRecord(t, a, data.KindNote, false)
		sendRouteOpen(d, map[string]any{"ref": data.RefText(ref)})
		if got := strings.Contains(a.Status(), "→"); got != on {
			t.Errorf("jumpStatusLine=%v: status %q", on, a.Status())
		}
	}
}

// With routes.archivedFallback on, an archived record whose default route's
// guard fails (and which declares no fallback) tries archived before show.
func TestRouteArchivedFallbackSetting(t *testing.T) {
	for on, want := range map[bool]string{true: "→ Archived", false: "→ Show page"} {
		a, d := newRouteApp(t, map[string]any{SetRoutesArchivedFallback: on})
		builtin, err := routes.Embedded()
		if err != nil {
			t.Fatal(err)
		}
		set := routes.NewSet(builtin, []routes.Route{{Path: "note.board", SubjectKind: data.KindNote, Name: "board",
			PageTemplate: "show:{{ref}}", FocusRef: "{{ref}}", When: "!facts.archived", IsDefault: true, Source: routes.SourceUser}})
		a.nav.routing.set = &set
		ref := routeTestRecord(t, a, data.KindNote, true)
		sendRouteOpen(d, map[string]any{"ref": data.RefText(ref)})
		if !strings.Contains(a.Status(), want) {
			t.Errorf("archivedFallback=%v: status %q, want %q", on, a.Status(), want)
		}
	}
}

func TestRouteRevealClearsFilterSetting(t *testing.T) {
	for _, on := range []bool{true, false} {
		a, _ := newRouteApp(t, map[string]any{SetRoutesRevealClearsFilter: on})
		ref := routeTestRecord(t, a, data.KindNote, false)
		a.Shell.State = a.openKindIndex(a.State(), data.KindNote, routeSchemeIndex)
		const id = "index:note/noun.table"
		a.records(id, data.KindNote).Query = "no row matches this"
		a.Shell.State = a.jumpRoute(a.State(), ref, "index")
		cleared := a.records(id, data.KindNote).Query == ""
		if cleared != on {
			t.Errorf("revealClearsFilter=%v: filter cleared %v (status %q)", on, cleared, a.Status())
		}
	}
}

// @ and g @ are data rows guarded on facts.hasRef, with no motion or
// editing tag on route.open, so the ctrl+a leader mirrors them in live panes.
func TestRouteBindingsAreDataRows(t *testing.T) {
	rows := DefaultBindings()
	for _, keys := range [][]string{{"@"}, {"g", "@"}} {
		if !slices.ContainsFunc(rows, func(b core.Binding) bool {
			return slices.Equal(b.Keys, keys) && b.Command == CmdRouteOpen && b.When == "facts.hasRef"
		}) {
			t.Errorf("no route.open row for %v", keys)
		}
	}
	for _, sp := range CommandSpecs() {
		if sp.ID == CmdRouteOpen && (slices.Contains(sp.Tags, "motion") || slices.Contains(sp.Tags, "editing")) {
			t.Errorf("route.open tags %v block the leader mirror", sp.Tags)
		}
	}
}

// routeProjectRecord makes a record of kind in a new project (its task field
// names the project).
func routeProjectRecord(t *testing.T, a *App, kind string) (project, rec core.Ref) {
	t.Helper()
	p, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "route project"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: map[string]any{"title": "route subject " + kind, "task": p.Ref()}}, User)
	if err != nil {
		t.Fatal(err)
	}
	return p.Ref(), r.Ref()
}

// assertRevealed checks the jump landed on the project's tab with the focus
// on the section's container and its selection on want.
func assertRevealed(t *testing.T, a *App, project core.Ref, container string, want core.Ref) {
	t.Helper()
	s := a.State()
	tab := projectTabID(project.ID)
	if s.ActivePage != tab {
		t.Fatalf("on %q, want %q (status %q)", s.ActivePage, tab, a.Status())
	}
	if got, _ := a.subject(s, core.Command{}); s.ActiveFrame().FocusID != container || got != want {
		t.Fatalf("focus %q on %v, want %q on %v (status %q)", s.ActiveFrame().FocusID, got, container, want, a.Status())
	}
	if len(a.PageParams(tab)) != 0 {
		t.Errorf("section param not cleared: %v", a.PageParams(tab))
	}
}

// @ on a lane in a project opens that project's Portal at the Lanes section
// with the lane selected in the lanes tree.
func TestRouteOpenLaneLandsOnPortalLanes(t *testing.T) {
	a, d := newRouteApp(t, nil)
	project, lane := routeProjectRecord(t, a, data.KindLane)
	sendRouteOpen(d, map[string]any{"ref": data.RefText(lane)})
	assertRevealed(t, a, project, projectLanesTree, lane)
	if !strings.Contains(a.Status(), "Project Portal › Lanes") {
		t.Errorf("status = %q", a.Status())
	}
}

// Reveal in a table: a filter that hides the row is cleared and the row
// selected in the route's component.
func TestRouteRevealSelectsTableRowThroughFilter(t *testing.T) {
	a, d := newRouteApp(t, nil)
	project, doc := routeProjectRecord(t, a, data.KindDocument)
	a.Shell.State = a.jumpRoute(a.State(), doc, "")
	a.projectCtrl().tables[projectDocumentsTable].Filter("no row matches this", "")
	a.Shell.State = a.openSpace(a.State(), SpaceProjects)
	sendRouteOpen(d, map[string]any{"ref": data.RefText(doc)})
	assertRevealed(t, a, project, projectDocumentsTable, doc)
}

// @ on a pane in a project opens it inline in its Portal's Panes section
// with its terminal attached (pane.portal, mode live): the route's mode runs
// after the reveal selected the pane in the panes tree.
func TestRouteOpenPaneInlineLiveInPortal(t *testing.T) {
	a, d := newRouteApp(t, nil)
	project, pane := routeProjectRecord(t, a, data.KindPane)
	sendRouteOpen(d, map[string]any{"ref": data.RefText(pane)})
	s := a.State()
	if s.ActivePage != projectTabID(project.ID) || a.activeChildPaneID(s) != pane.ID {
		t.Fatalf("on %q child pane %q, want %q inline (status %q)", s.ActivePage, a.activeChildPaneID(s), pane.ID, a.Status())
	}
	if s.ActiveFrame().Mode != ModeTerminal || a.proj.childPaneReturnFocus[project.ID] != projectPanesTree {
		t.Fatalf("mode %q, returns to %q", s.ActiveFrame().Mode, a.proj.childPaneReturnFocus[project.ID])
	}
}

// An archived lane fails the Portal guard and falls back to its noun's
// Archived page (archived:lane), selected there, with the global archived
// toggle left alone.
func TestRouteOpenArchivedLaneLandsOnArchivedLanes(t *testing.T) {
	a, d := newRouteApp(t, nil)
	_, lane := routeProjectRecord(t, a, data.KindLane)
	_, active := routeProjectRecord(t, a, data.KindLane)
	if _, _, err := a.Store.Archive(lane, User); err != nil {
		t.Fatal(err)
	}
	sendRouteOpen(d, map[string]any{"ref": data.RefText(lane)})
	if a.State().ActivePage != "archived:lane" || !strings.Contains(a.Status(), "→ Archived") || !strings.Contains(a.Status(), "skipped portal") {
		t.Fatalf("on %q, status %q", a.State().ActivePage, a.Status())
	}
	if got, _ := a.subject(a.State(), core.Command{}); got != lane || a.Focus() != "archived:lane/noun.table" {
		t.Errorf("selected %v in %q, want %v", got, a.Focus(), lane)
	}
	if a.nav.showArchived || selectTableRef(a.records(a.Focus(), data.KindLane), active) {
		t.Errorf("showArchived %v; the archived page lists an active lane", a.nav.showArchived)
	}
}

// One template page opens every noun's index: a built-in noun, a meta-noun
// (route) and its archived page, each table bound to the kind with its own
// state and the schema's default columns.
func TestNounIndexTemplatePages(t *testing.T) {
	a, d := newRouteApp(t, nil)
	for route, kind := range map[string]string{"index:task": data.KindTask, "index:route": "route", "archived:lane": data.KindLane} {
		d.Send(core.CommandEvent{Command: core.Command{ID: core.CmdPageOpen, Args: map[string]any{"id": route}, Actor: User}})
		table := route + "/noun.table"
		if a.Space() != route || a.kindOfTable(table) != kind {
			t.Fatalf("page.open %s: on %q, table kind %q (status %q)", route, a.Space(), a.kindOfTable(table), a.Status())
		}
		if title := nounPlural(a.schema(kind)); !strings.Contains(d.Frame(), title) {
			t.Errorf("%s does not show %q:\n%s", route, title, d.Frame())
		}
	}
	if _, ok := a.templatePage("index:no.such.noun"); ok {
		t.Error("a pattern bound to an unregistered kind opened a page")
	}
}

// A hierarchical noun's index page shows its tree (the template's layout:
// hierarchy), and moving in the tree moves the table's selection and the
// detail panel with it. (g t, flat nouns and the work.hierarchyLayout opt-out
// on an index page: TestUniversalTreeLanesDefaultsEditFoldIndentStatusAndToggle.)
func TestNounIndexTreeView(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{SetOutlineStartCollapsed: false})
	parent := mkRec(t, a, data.KindLane, map[string]any{"title": "Parent lane"})
	mkRec(t, a, data.KindLane, map[string]any{"title": "Child lane", "parentLane": parent.Ref()})
	id := openIndexPage(t, a, d, data.KindLane)
	if tid, kind, ok := a.indexTree(a.State()); !ok || tid != id || kind != data.KindLane || a.Focus() != id || !strings.Contains(d.Frame(), "tree") {
		t.Fatalf("index:lane is not a tree (focus %q):\n%s", a.Focus(), d.Frame())
	}
	a.trees.indexModel(id).Reveal(parent.ID)
	d.Keys("j")
	row, ok := a.nav.tables[id].FocusedRow()
	if !ok || data.Text(row.Cells["title"]) != "Child lane" {
		t.Fatalf("j in the tree did not select the child in the table (row %v)", row.Cells)
	}
	view := a.View(a.State())
	if detail := view.ByID("index:lane/noun.detail"); detail == nil || !strings.Contains(detail.Title, "Child lane") {
		t.Fatalf("the detail panel does not follow the tree: %+v", detail)
	}
}

// An index page's tree lists what its table lists. index:{kind} follows the
// global archived toggle (A), as 2 Work does (archived:{kind} stays archived
// only): with A off both list active records only, with A on both list the
// archived lane, so g t neither adds nor drops archived rows.
func TestNounIndexTreeFollowsPageArchiveStatus(t *testing.T) {
	a, d := newRouteApp(t, map[string]any{SetOutlineStartCollapsed: false})
	parent := mkRec(t, a, data.KindLane, map[string]any{"title": "Parent lane"})
	gone := mkRec(t, a, data.KindLane, map[string]any{"title": "Archived child lane", "parentLane": parent.Ref()})
	if _, _, err := a.Store.Archive(gone.Ref(), User); err != nil {
		t.Fatal(err)
	}
	id := openIndexPage(t, a, d, data.KindLane)
	tableHas := func(title string) bool {
		d.Frame()
		for _, r := range a.nav.tables[id].Rows {
			if data.Text(r.Cells["title"]) == title {
				return true
			}
		}
		return false
	}
	for _, on := range []bool{false, true} {
		if on {
			d.Keys("A")
		}
		if a.treeShowArchived(id) != on || a.treeShowArchived(workTable) != on {
			t.Fatalf("A %v: treeShowArchived index %v, work %v", on, a.treeShowArchived(id), a.treeShowArchived(workTable))
		}
		frame := d.Frame()
		if !strings.Contains(frame, "Parent lane") || strings.Contains(frame, "Archived child lane") != on {
			t.Fatalf("A %v: index:lane tree shows the archived lane %v, want %v:\n%s", on, !on, on, frame)
		}
		if tableHas("Archived child lane") != on {
			t.Fatalf("A %v: index:lane table lists the archived lane %v", on, !on)
		}
	}
	if panel := a.indexTreeView(id, data.KindLane, id+".tree"); !slices.ContainsFunc(panel.Badges, func(b ui.Badge) bool { return b.Text == "archived" }) {
		t.Fatalf("index:lane tree with A on lacks the archived badge: %+v", panel.Badges)
	}
}

// route.open with a noun kind and no ref opens that noun's index page, as
// pick=kinds with a kind does; g n counts follow the page, not A.
func TestRouteOpenKindAndNounCounts(t *testing.T) {
	a, d := newRouteApp(t, nil)
	sendRouteOpen(d, map[string]any{"kind": data.KindTask})
	if a.Space() != "index:task" {
		t.Fatalf("route.open {kind: task}: on %q, status %q", a.Space(), a.Status())
	}
	sendRouteOpen(d, map[string]any{"kind": data.KindLane, "view": routes.ArchivedName})
	if a.Space() != "archived:lane" {
		t.Fatalf("route.open {kind: lane, view: archived}: on %q", a.Space())
	}

	routeTestRecord(t, a, data.KindLane, false)
	routeTestRecord(t, a, data.KindLane, true)
	total := func(archived bool) int {
		res, err := a.Store.Query(data.Query{Kind: data.KindLane, IncludeArchived: archived, Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		return res.Total
	}
	active, all := total(false), total(true)
	a.nav.showArchived = true
	if got := a.nounCount(data.KindLane, routeSchemeIndex); got != active {
		t.Fatalf("index count with A on = %d, want the %d active lanes", got, active)
	}
	if got := a.nounCount(data.KindLane, routes.ArchivedName); got != all-active {
		t.Fatalf("archived count = %d, want %d", got, all-active)
	}
}

// g ' picks a noun and opens its Archived page.
func TestArchivedKindsPickerKey(t *testing.T) {
	a, d := newRouteApp(t, nil)
	routeTestRecord(t, a, data.KindLane, true)
	d.Keys("g", "'")
	if a.Modal() != "nouns" || !strings.Contains(d.Frame(), "archived:lane") {
		t.Fatalf("g ': modal %q\n%s", a.Modal(), d.Frame())
	}
	d.Keys("/")
	d.Type("lanes")
	d.Keys("enter")
	if a.Space() != "archived:lane" {
		t.Fatalf("on %q, status %q", a.Space(), a.Status())
	}
}

// A surface acting on a record opens it at its kind's actDefault route:
// Needs Me opens a lane at its claimed live pane, while @ keeps the lane's
// Portal section.
func TestRouteActDefaultOpensLaneClaimedPane(t *testing.T) {
	a, _ := newRouteApp(t, nil)
	_, lane := routeProjectRecord(t, a, data.KindLane)
	pane := routeTestRecord(t, a, data.KindPane, false)
	if _, _, err := a.Store.Relate(data.RelateInput{From: lane, Kind: data.RelClaim, To: pane}, User); err != nil {
		t.Fatal(err)
	}
	a.Shell.State = a.openNeedsMeEntry(a.State(), data.NeedsMeEntry{Title: "lane", TargetKind: lane.Kind, TargetID: lane.ID})
	if got := a.selectedRailPaneID(); a.State().ActivePage != SpacePanes || got != pane.ID {
		t.Errorf("on %q pane %q, want the claimed pane %q (status %q)", a.State().ActivePage, got, pane.ID, a.Status())
	}
}

// A ui.page record card opens the page on its site in page mode with the
// first widget focused (page.site, mode page).
func TestRouteRecordCardOpensPageInPageMode(t *testing.T) {
	a, _ := newRouteApp(t, nil)
	pane := routeTestRecord(t, a, data.KindPane, false)
	res, err := a.Router.CreatePage(User, mcpui.CreatePageArgs{Pane: pane.ID, Title: "card target", Root: ui.ViewNode{
		Kind: ui.KindTable, ID: "target.table", Focusable: true, Traits: []string{"nav", "filter"},
		Props: map[string]any{"columns": []any{"a"}, "rows": []any{map[string]any{"a": "x"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	a.Shell.State = a.actOnRoute(a.State(), core.Ref{Kind: data.KindPage, ID: res.ID})
	s := a.State()
	if s.ActiveFrame().Mode != ModePage || a.activeSitePageIDFor(s) != res.ID {
		t.Fatalf("mode %q on page %q, want page mode on %q (status %q)", s.ActiveFrame().Mode, a.activeSitePageIDFor(s), res.ID, a.Status())
	}
	if first := a.firstCanvasWidgetID(s); first == "" || s.ActiveFrame().FocusID != first {
		t.Errorf("focus %q, want the first widget %q", s.ActiveFrame().FocusID, first)
	}
}

// The ' picker's app pages are app routes (data): a route added to the set is
// listed with its label and opens its verb with its pageParams, and
// route.open opens an app route by path from anywhere.
func TestPagePickerOpensAppRoutes(t *testing.T) {
	a, d := newRouteApp(t, nil)
	set := routes.NewSet(a.routeSet().All(), []routes.Route{{Path: "app.modes", SubjectKind: routes.AppKind, Name: "modes", Label: "Mode inspector",
		PageTemplate: "verb:inspect.open", PageParams: map[string]string{"what": "modes"}, Source: routes.SourceUser}})
	a.nav.routing.set = &set
	d.Keys("'")
	d.Type("mode inspector")
	d.Keys("enter")
	if pm := a.activePicker("inspect"); a.Modal() != "inspect" || pm == nil || pm.Model().Title != "Modes" {
		t.Fatalf("the app route did not open the mode inspector: modal %q, status %q", a.Modal(), a.Status())
	}
	d.Keys("esc", "esc")
	sendRouteOpen(d, map[string]any{"route": "app.settings"})
	if a.Modal() != "settings" {
		t.Fatalf("route.open route=app.settings: modal %q, status %q", a.Modal(), a.Status())
	}
}
