package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// isolationKeys are the keys that used to reach the page behind a modal:
// focus steps, motions, the filter, record.new, the match mode, history and
// the tab slots.
var isolationKeys = []string{"tab", "shift+tab", "j", "k", "h", "l", "/", "n", "M", "ctrl+o", "1", "2"}

// isolationModals are the modals the invariant opens, each from an index
// page with its table focused.
var isolationModals = []struct {
	name  string
	modal string
	open  func(a *App, d *Driver)
}{
	{"record.page classic", recordPageModalID, func(a *App, d *Driver) {
		setAppSetting(a, SetShowLayout, views.ShowLayoutClassic)
		d.Keys("e")
	}},
	{"record.page ledger", recordPageModalID, func(a *App, d *Driver) {
		setAppSetting(a, SetShowLayout, views.ShowLayoutLedger)
		d.Keys("e")
	}},
	{"form", "form", func(a *App, d *Driver) {
		d.Send(core.CommandEvent{Command: core.Command{ID: "record.edit", Args: map[string]any{"surface": EditSurfaceForm}, Actor: User}})
	}},
	{"picker", "", func(a *App, d *Driver) { d.Keys("'") }},
	{"confirm", "confirm", func(a *App, d *Driver) {
		setAppSetting(a, SetConfirmQuit, true)
		d.Keys("Q")
	}},
	{"palette", "", func(a *App, d *Driver) { d.Keys(":") }},
}

// background is what a modal must leave alone on the page behind it.
type background struct {
	page     string
	focus    string
	selected map[string]int // every table's selected row
	scopes   []string       // the page's own scopes (its context chain, less the app and trait frames)
}

func backgroundOf(a *App) background {
	s := a.State()
	bg := background{page: s.ActivePage, focus: s.Pages[s.ActivePage].FocusID, selected: map[string]int{}}
	for id, tbl := range a.nav.tables {
		bg.selected[id] = tbl.SelectedIdx
	}
	return bg
}

// checkBackground fails when the page behind the modal changed.
func checkBackground(t *testing.T, a *App, want background, when string) {
	t.Helper()
	got := backgroundOf(a)
	if got.page != want.page {
		t.Fatalf("%s: ActivePage switched from %q to %q", when, want.page, got.page)
	}
	if got.focus != want.focus {
		t.Fatalf("%s: the background page's focus moved from %q to %q", when, want.focus, got.focus)
	}
	for id, idx := range want.selected {
		if got.selected[id] != idx {
			t.Fatalf("%s: background table %q SelectedIdx moved from %d to %d", when, id, idx, got.selected[id])
		}
	}
	if a.nav.filterTarget != "" && !strings.HasPrefix(a.nav.filterTarget, "modal.") && a.nav.tables[a.nav.filterTarget] != nil {
		t.Fatalf("%s: the filter started on the background table %q", when, a.nav.filterTarget)
	}
}

// checkIsolated fails when the open modal's focus or context chain reaches
// outside the topmost overlay.
func checkIsolated(t *testing.T, a *App, bg background, when string) {
	t.Helper()
	s := a.State()
	root := a.View(s)
	focus := s.ActiveFrame().FocusID
	var overlay *ui.ViewNode
	for _, n := range root.Ancestors(focus) {
		if n.Kind == ui.KindOverlay {
			overlay = n
			break
		}
	}
	if overlay == nil {
		t.Fatalf("%s: FocusID %q is not inside the modal overlay (modal %q)", when, focus, a.Modal())
	}
	// The overlay holding the focus is the topmost one: a focus left in a
	// lower modal of a stack fails here.
	if trap := ui.FocusTrap(&root); trap == nil || trap.ID != overlay.ID {
		t.Fatalf("%s: FocusID %q is in overlay %q, not in the topmost overlay %v (stack %v)", when, focus, overlay.ID, trapID(trap), a.modals.IDs())
	}
	facts := a.Shell.AppFacts(s)
	chain := ui.ContextChain(root, focus, facts)
	// The chain is the overlay's own: nothing of the tree around it is in it.
	if own := ui.ContextChain(*overlay, focus, facts); !reflect.DeepEqual(chain, own) {
		t.Fatalf("%s: the context chain holds frames from outside the overlay:\n got %v\nwant %v", when, chainScopes(chain), chainScopes(own))
	}
	for _, scope := range chainScopes(chain) {
		if slices.Contains(bg.scopes, scope) {
			t.Fatalf("%s: background scope %q is in the modal's context chain %v", when, scope, chainScopes(chain))
		}
	}
	// No focus step can leave the overlay either.
	for _, n := range a.focusables(s) {
		if !slices.ContainsFunc(root.Ancestors(n.ID), func(p *ui.ViewNode) bool { return p.Kind == ui.KindOverlay }) {
			t.Fatalf("%s: background node %q is focusable behind the modal", when, n.ID)
		}
	}
}

func trapID(trap *ui.ViewNode) string {
	if trap == nil {
		return "(none)"
	}
	return trap.ID
}

func chainScopes(chain []core.ContextFrame) []string {
	out := make([]string, len(chain))
	for i, f := range chain {
		out[i] = f.Scope
	}
	return out
}

// pageScopes are the scopes only the page gives the chain: not the app
// frame, not a trait and not a noun kind (a record in a modal has those too).
func pageScopes(a *App, chain []core.ContextFrame) []string {
	var out []string
	for _, scope := range chainScopes(chain) {
		if scope == "" || scope == "app" || strings.HasPrefix(scope, "trait.") || isNounKind(a, scope) {
			continue
		}
		out = append(out, scope)
	}
	return out
}

func isNounKind(a *App, scope string) bool {
	_, ok := a.Store.Registry().Get(scope)
	return ok
}

// TestModalIsolationInvariant opens each modal over a populated index page
// and presses every key that used to leak. For every modal and key: the
// focus stays inside the modal's overlay, the context chain holds no scope
// of the page behind it, the background table's selection and the active
// page never change, and no other modal opens over it.
func TestModalIsolationInvariant(t *testing.T) {
	pages := []struct{ id string }{{SpaceWork}, {"index:" + data.KindTask}}
	for _, pg := range pages {
		for _, tc := range isolationModals {
			t.Run(pg.id+"/"+tc.name, func(t *testing.T) {
				a, d := demo(t)
				d.Send(core.CommandEvent{Command: core.Command{ID: core.CmdPageOpen, Args: map[string]any{"id": pg.id}, Actor: User}})
				_ = d.Frame()
				if a.State().ActivePage != pg.id {
					t.Fatalf("page %q did not open (on %q, status %q)", pg.id, a.State().ActivePage, a.Status())
				}
				tbl := a.nav.tables[a.Focus()]
				if tbl == nil || len(tbl.Items()) < 3 {
					t.Fatalf("page %q: focus %q is not a populated table", pg.id, a.Focus())
				}
				d.Keys("j") // off the first row, so a leaked k or j shows
				open := func() {
					tc.open(a, d)
					_ = d.Frame()
					if a.Modal() == "" || (tc.modal != "" && a.Modal() != tc.modal) {
						t.Fatalf("%s did not open (modal %q, mode %q, status %q)", tc.name, a.Modal(), a.Mode(), a.Status())
					}
				}
				bg := backgroundOf(a)
				bg.scopes = pageScopes(a, ui.ContextChain(a.View(a.State()), a.Focus(), nil))
				if len(bg.scopes) == 0 {
					t.Fatalf("page %q gives the context chain no scope of its own", pg.id)
				}
				open()
				opened := a.Modal()
				checkIsolated(t, a, bg, "on open")
				for _, key := range isolationKeys {
					d.Keys(key)
					when := tc.name + " after " + key
					checkBackground(t, a, bg, when)
					if a.Modal() == "" {
						open() // the key closed it (n answers a confirm): go on with a fresh one
						continue
					}
					// A key of the page behind (n: record.new) must not act through the modal.
					if a.Modal() != opened {
						t.Fatalf("%s: the key opened %q over %q: a key of the page behind leaked", when, a.Modal(), opened)
					}
					checkIsolated(t, a, bg, when)
				}
			})
		}
	}
}
