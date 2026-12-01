package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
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

// A pane's built-in default route (pane.screen) opens the Panes screen.
func TestRouteOpenPaneDefaultOpensScreen(t *testing.T) {
	a, d := newRouteApp(t, nil)
	ref := routeTestRecord(t, a, data.KindPane, false)
	a.Shell.State = a.openSpace(a.State(), SpaceProjects)
	sendRouteOpen(d, map[string]any{"ref": data.RefText(ref)})
	if a.State().ActivePage != SpacePanes || !strings.Contains(a.Status(), "Panes › Screen") {
		t.Fatalf("page %q status %q", a.State().ActivePage, a.Status())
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
		a.Shell.State = a.browse(a.State(), data.KindNote)
		a.records(workTable, a.workKind()).Query = "no row matches this"
		a.Shell.State = a.jumpRoute(a.State(), ref, "index")
		cleared := a.records(workTable, a.workKind()).Query == ""
		if cleared != on {
			t.Errorf("revealClearsFilter=%v: filter cleared %v (status %q)", on, cleared, a.Status())
		}
	}
}

// @ and g @ are data rows guarded on facts.hasRef, with no motion or
// editing tag on route.open, so the ctrl+a leader mirrors them in live panes.
func TestRouteBindingsAreDataRows(t *testing.T) {
	rows := dataBindings()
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

// Reveal in a tree: a pane in a project lands selected in the Portal's
// panes tree (pane.portal, the pane default).
func TestRouteRevealSelectsTreeNode(t *testing.T) {
	a, d := newRouteApp(t, nil)
	project, pane := routeProjectRecord(t, a, data.KindPane)
	sendRouteOpen(d, map[string]any{"ref": data.RefText(pane)})
	assertRevealed(t, a, project, projectPanesTree, pane)
}

// An archived lane fails the Portal guard and falls back off the Portal, to
// the archived index.
func TestRouteOpenArchivedLaneFallsBackOffPortal(t *testing.T) {
	a, d := newRouteApp(t, nil)
	_, lane := routeProjectRecord(t, a, data.KindLane)
	if _, _, err := a.Store.Archive(lane, User); err != nil {
		t.Fatal(err)
	}
	sendRouteOpen(d, map[string]any{"ref": data.RefText(lane)})
	if a.State().ActivePage != SpaceWork || !strings.Contains(a.Status(), "→ Archived") || !strings.Contains(a.Status(), "skipped portal") {
		t.Fatalf("on %q, status %q", a.State().ActivePage, a.Status())
	}
	if got, _ := a.subject(a.State(), core.Command{}); got != lane {
		t.Errorf("selected %v, want %v", got, lane)
	}
}

// routes.actOn: Needs Me (and the Queue's J, record cards) open a lane at its
// claimed live pane; with the list empty they open its default route, as @.
func TestRouteActOnSetting(t *testing.T) {
	for _, names := range [][]string{nil, {}} {
		var settings map[string]any
		if names != nil {
			settings = map[string]any{SetRoutesActOn: ""}
		}
		a, _ := newRouteApp(t, settings)
		project, lane := routeProjectRecord(t, a, data.KindLane)
		pane := routeTestRecord(t, a, data.KindPane, false)
		if _, _, err := a.Store.Relate(data.RelateInput{From: lane, Kind: data.RelClaim, To: pane}, User); err != nil {
			t.Fatal(err)
		}
		a.Shell.State = a.openNeedsMeEntry(a.State(), data.NeedsMeEntry{Title: "lane", TargetKind: lane.Kind, TargetID: lane.ID})
		if names == nil {
			if got := a.selectedRailPaneID(); a.State().ActivePage != SpacePanes || got != pane.ID {
				t.Errorf("actOn default: on %q pane %q, want the claimed pane %q (status %q)", a.State().ActivePage, got, pane.ID, a.Status())
			}
			continue
		}
		assertRevealed(t, a, project, projectLanesTree, lane)
	}
}
