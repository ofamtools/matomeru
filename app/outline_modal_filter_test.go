package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ptyhost"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
)

// seedFilterOutline adds a root task with three branches of two leaves each
// (nine descendants at two levels); "zebra" matches one leaf per branch.
func seedFilterOutline(t *testing.T, a *App) data.Record {
	t.Helper()
	root := mkRec(t, a, data.KindTask, map[string]any{"title": "Filter Root"})
	for _, branch := range []string{"Alpha Branch", "Beta Branch", "Gamma Branch"} {
		b := mkRec(t, a, data.KindTask, map[string]any{"title": branch, "parent": root.Ref()})
		for _, leaf := range []string{"zebra leaf", "otter leaf"} {
			mkRec(t, a, data.KindTask, map[string]any{"title": branch[:4] + " " + leaf, "parent": b.Ref()})
		}
	}
	return root
}

// outlineModalSurfaces open every modal that shows the task outline, with
// the focus on its tree.
func outlineModalSurfaces() []struct {
	name string
	open func(t *testing.T) (*App, *Driver)
} {
	return []struct {
		name string
		open func(t *testing.T) (*App, *Driver)
	}{
		{"outline over an index page", func(t *testing.T) (*App, *Driver) {
			a, d := demo(t)
			seedFilterOutline(t, a)
			openIndexPage(t, a, d, data.KindTask)
			d.Keys("T")
			return a, d
		}},
		{"hoisted outline", func(t *testing.T) (*App, *Driver) {
			a, d := demo(t)
			root := seedFilterOutline(t, a)
			a.Shell.State = a.show(a.State(), root.Ref())
			d.Send(wakeMsg())
			d.Keys("T")
			revealTreeRecord(a.trees.outlineModel(), root.ID)
			d.Keys("=")
			if !a.trees.outlineModel().Hoisted() {
				t.Fatalf("= did not hoist the outline (status %q)", a.Status())
			}
			return a, d
		}},
		{"outline over a live terminal", func(t *testing.T) (*App, *Driver) {
			a, d := demoLegacy(t)
			host := newLaunchCaptureHost()
			a.panes.Host = host
			a.panes.Term = ptyhost.NewController(host)
			seedFilterOutline(t, a)
			d.Keys("enter")
			if a.Mode() != ModeTerminal {
				t.Fatalf("enter did not attach the pane (mode %q)", a.Mode())
			}
			d.Keys("ctrl+a", "T")
			return a, d
		}},
	}
}

// lastLine is the frame's bottom line (the filter bar while filtering).
func lastLine(frame string) string {
	lines := strings.Split(strings.TrimRight(frame, "\n"), "\n")
	return lines[len(lines)-1]
}

// Each outline modal filters the way a page does: / opens the filter bar
// for the modal's tree, typing narrows the rows to matches and keeps their
// ancestors, enter keeps the filter, M cycles the match mode, / esc returns
// to the kept query, ctrl+x clears it, and esc on a fresh filter drops it.
func TestOutlineModalsFilterLikeAPage(t *testing.T) {
	for _, sf := range outlineModalSurfaces() {
		t.Run(sf.name, func(t *testing.T) {
			a, d := sf.open(t)
			if a.Modal() != "outline" || a.Focus() != outlineTree {
				t.Fatalf("outline not open on its tree (modal %q, focus %q)", a.Modal(), a.Focus())
			}
			tm := a.trees.outlineModel()
			unfiltered := len(tm.Flatten())

			d.Keys("/")
			d.Type("zeb")
			d.Keys("esc")
			if tm.IsFiltered() || len(tm.Flatten()) != unfiltered {
				t.Fatalf("esc on a fresh filter kept %q (%d rows, want %d)", tm.FilterQuery(), len(tm.Flatten()), unfiltered)
			}

			d.Keys("/")
			if a.Mode() != ModeFilter || a.nav.filterTarget != outlineTree {
				t.Fatalf("/ did not filter the outline (mode %q, target %q, status %q)", a.Mode(), a.nav.filterTarget, a.Status())
			}
			d.Type("zebra")
			frame := d.Frame()
			if bar := lastLine(frame); !strings.Contains(bar, "/zebra█") {
				t.Fatalf("no filter bar for the outline: %q", bar)
			}
			for _, want := range []string{"Filter Root", "Alpha Branch", "Alph zebra leaf", "Beta zebra leaf", "Gamm zebra leaf"} {
				if !strings.Contains(frame, want) {
					t.Errorf("filtered outline lacks %q:\n%s", want, frame)
				}
			}
			if strings.Contains(frame, "otter") {
				t.Errorf("filtered outline still draws non-matches:\n%s", frame)
			}

			d.Keys("enter")
			if a.Mode() != ModeOutline || tm.FilterQuery() != "zebra" || strings.Contains(d.Frame(), "otter") {
				t.Fatalf("enter did not keep the filter in the outline (mode %q, query %q)", a.Mode(), tm.FilterQuery())
			}
			d.Keys("M")
			if tm.FilterMode() != traits.MatchFuzzy {
				t.Errorf("M left the match mode at %q, want fuzzy", tm.FilterMode())
			}
			d.Keys("/")
			d.Type("x")
			d.Keys("esc")
			if tm.FilterQuery() != "zebra" {
				t.Errorf("/ esc did not return to the kept query: %q", tm.FilterQuery())
			}
			d.Keys("/", "ctrl+x", "enter")
			if tm.IsFiltered() || len(tm.Flatten()) != unfiltered || a.Modal() != "outline" {
				t.Errorf("ctrl+x did not clear the outline filter (query %q, modal %q)", tm.FilterQuery(), a.Modal())
			}
		})
	}
}

// Known gap: after enter the cursor stays where it was, which is a context
// row when the filter kept it only as an ancestor of matches. The tree
// widget (ochazuke tree.Model.Filter, then Clamp) keeps any visible
// selection; moving it to the first match belongs in the library.
func TestOutlineModalFilterCursorOnMatch(t *testing.T) {
	t.Skip("known gap: ochazuke tree.Model.Filter keeps a context-row selection; needs the library to select the first match")
	a, d := outlineModalSurfaces()[0].open(t)
	d.Keys("/")
	d.Type("zebra")
	d.Keys("enter")
	if row, ok := a.trees.outlineModel().Focused(); !ok || !strings.Contains(row.Node.Label, "zebra") {
		t.Fatalf("cursor on %q after enter, want a match", row.Node.Label)
	}
}

// A record form stacked over the outline (e with edit.surface form) filters
// its fields with /, like the Settings form: every form modal declares the
// filter, not only the one the settings catalog's form view names.
func TestFormOverOutlineFilters(t *testing.T) {
	a, d := outlineModalSurfaces()[0].open(t)
	a.cfg.userSettings[SetEditSurface] = EditSurfaceForm
	a.reloadSettings()
	a.applySettings()
	d.Keys("e")
	fm := a.topFormModal()
	if fm == nil || a.Mode() != ModeForm {
		t.Fatalf("e did not open a record form over the outline (modal %q, mode %q)", a.Modal(), a.Mode())
	}
	d.Keys("/")
	if a.Mode() != ModeFilter {
		t.Fatalf("/ in the record form did not start a filter (mode %q, status %q)", a.Mode(), a.Status())
	}
	d.Type("workStatus")
	if frame := d.Frame(); !strings.Contains(frame, "workStatus") || strings.Contains(frame, "forAgent") {
		t.Fatalf("the form did not narrow to workStatus:\n%s", frame)
	}
	if got := a.filterRegistry().Get(fm.FocusID()); got != fm.Model() {
		t.Fatalf("%s registers %T, want the record form", fm.FocusID(), got)
	}
	d.Keys("enter")
	if a.Mode() != ModeForm || !fm.Model().IsFiltered() {
		t.Fatalf("enter did not keep the form filter (mode %q)", a.Mode())
	}

	// form.filter off: the form declares no filter and / does nothing.
	a.cfg.userSettings[SetFormFilter] = false
	a.reloadSettings()
	a.applySettings()
	if fm.Model().FilterSpec != nil || fm.Model().IsFiltered() {
		t.Fatal("form.filter=false left the form filterable or filtered")
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: "filter.start", Actor: User}})
	if a.Mode() == ModeFilter && a.nav.filterTarget == fm.FocusID() {
		t.Fatal("form.filter=false still filters the record form")
	}
}
