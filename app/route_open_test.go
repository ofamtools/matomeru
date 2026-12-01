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
