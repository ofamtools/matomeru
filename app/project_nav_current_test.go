package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"

	"ofam.dev/ochazuke/ui"
)

// navCurrentRows returns the IDs of every Project left-nav row marked as the
// record the content panel shows, in drawing order.
func navCurrentRows(a *App) []string {
	root := a.View(a.State())
	nav := root.Find("project.nav")
	if nav == nil {
		return nil
	}
	var out []string
	var walk func(n *ui.ViewNode)
	walk = func(n *ui.ViewNode) {
		if n.Facts != nil && n.Facts["navCurrent"] == true {
			out = append(out, n.ID)
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
	}
	walk(nav)
	return out
}

// navFrameLine returns the left-nav column of the frame line holding the
// current-row marker, or "" (the pane Pages TOC to its right uses the same
// glyph for its open page).
func navFrameLine(frame string) string {
	for line := range strings.SplitSeq(frame, "\n") {
		if r := []rune(line); len(r) > 32 && strings.Contains(string(r[:32]), "◆") {
			return string(r[:32])
		}
	}
	return ""
}

type navCurrentFixture struct {
	app   *App
	drv   *Driver
	store *data.Store
	proj  data.Record
	panes []string // pane row focus IDs in drawing order
	docs  []string // document row focus IDs in drawing order
}

// setupNavCurrentFixture reproduces the 2026-11-29 screenshot: a project
// portal whose Panes section holds more rows than it shows (7 of 10), with
// several panes sharing one long title, and the Panes and Documents sections
// expanded.
func setupNavCurrentFixture(t *testing.T) navCurrentFixture {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	mk := func(kind string, fields map[string]any) data.Record {
		t.Helper()
		rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
		if err != nil {
			t.Fatalf("create %s: %v", kind, err)
		}
		return *rec
	}
	proj := mk(data.KindTask, map[string]any{"title": "Parity", "repo": "ofam/parity", "defaultDir": "/tmp/parity", "workStatus": "active"})
	for i := range 4 {
		mk(data.KindPane, map[string]any{"title": fmt.Sprintf("zsh · Downloads %d", i), "task": proj.Ref(), "cwd": "/tmp/parity"})
	}
	mk(data.KindPane, map[string]any{"title": "orchestrator · agy", "task": proj.Ref(), "cwd": "/tmp/parity", "runStatus": "running"})
	for i := range 5 {
		mk(data.KindPane, map[string]any{"title": fmt.Sprintf("claude: Matomeru - Task List after the Project Page milestone %d", i), "task": proj.Ref(), "cwd": "/tmp/parity", "runStatus": "running"})
	}
	for i := range 3 {
		mk(data.KindDocument, map[string]any{"title": fmt.Sprintf("Paritydoc-%d", i), "body": "body", "task": proj.Ref()})
	}

	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	setSettingForTest(t, a, SetProjectsNavSectionMaxItems, 7)
	d := NewDriver(a, 165, 70)
	d.Keys("P")
	if !isProjectTab(a.Space()) {
		t.Fatalf("P did not open the project portal: space=%q", a.Space())
	}
	rows := func(sec string) []string {
		var out []string
		for _, n := range a.focusables(a.State()) {
			if strings.HasPrefix(n.ID, projectNavNodePrefix+sec+".") {
				out = append(out, n.ID)
			}
		}
		return out
	}
	for _, sec := range []string{"documents", "panes"} {
		a.Shell.State = withFocus(a.State(), projectNavPrefix+sec)
		a.viewMemo.gen++
		d.Keys("l")
	}
	f := navCurrentFixture{app: a, drv: d, store: store, proj: proj, panes: rows("panes"), docs: rows("documents")}
	if len(f.panes) != 10 || len(f.docs) != 3 {
		t.Fatalf("fixture: %d pane rows, %d document rows", len(f.panes), len(f.docs))
	}
	return f
}

func (f navCurrentFixture) target(i int) projectNavTarget {
	t, _ := f.app.projectCtrl().navTarget(f.proj.ID, f.panes[i])
	return t
}

func assertOneCurrent(t *testing.T, a *App, want, step string) {
	t.Helper()
	if got := navCurrentRows(a); len(got) != 1 || got[0] != want {
		t.Fatalf("%s: current nav rows = %v, want exactly [%s]", step, got, want)
	}
}

// TestProjectNavMarksTheRecordTheContentShows covers the screenshot state and
// every route that changes the content: a pane opened live from outside the
// nav, detach, nav cursor moves, a jump driven from outside the nav (the CLI,
// MCP and pinned-agent routes), a folded section, and a non-pane noun.
func TestProjectNavMarksTheRecordTheContentShows(t *testing.T) {
	f := setupNavCurrentFixture(t)
	a, d := f.app, f.drv

	// Screenshot state: the ninth pane (outside the 7 shown rows) is live in
	// the content panel; the nav cursor was left on the Panes header.
	shown := f.target(8)
	a.Shell.State = a.openProjectChildPaneInPlace(withFocus(a.State(), projectNavPrefix+"panes"), f.proj.ID, shown.Ref.ID, "", true)
	a.viewMemo.gen++
	if a.Mode() != ModeTerminal || a.activeChildPaneID(a.State()) != shown.Ref.ID {
		t.Fatalf("setup: mode=%q child=%q", a.Mode(), a.activeChildPaneID(a.State()))
	}
	assertOneCurrent(t, a, f.panes[8], "live pane opened from outside the nav")
	d.Send(resize(165, 70))
	// The flag gutter (columns 2 to 4) leaves room for the title's first word.
	if line := navFrameLine(d.Frame()); !strings.Contains(line, "claude:") {
		t.Fatalf("the current row is not drawn in the capped Panes section:\n%s", d.Frame())
	}

	// Detach: the content still shows the pane.
	d.Keys("ctrl+a", "d")
	if a.Mode() == ModeTerminal {
		t.Fatal("ctrl+a d did not detach")
	}
	assertOneCurrent(t, a, f.panes[8], "after detach")

	// The nav cursor on the section header does not change the content.
	a.Shell.State = withMode(withFocus(a.State(), projectNavPrefix+"panes"), ModeNormal)
	a.viewMemo.gen++
	if a.activeChildPaneID(a.State()) != shown.Ref.ID {
		t.Fatal("focusing the Panes header changed the content")
	}
	assertOneCurrent(t, a, f.panes[8], "nav cursor on the header")

	// A cursor move onto a row previews that row: the mark follows.
	d.Keys("j")
	assertOneCurrent(t, a, f.panes[0], "cursor preview")

	// A jump from outside the nav (CLI / MCP / pinned agent route).
	other := f.target(2)
	pane, err := f.store.Get(*other.Ref)
	if err != nil {
		t.Fatal(err)
	}
	a.Shell.State = a.jumpRoute(a.dropModals(a.State()), pane.Ref(), "")
	a.viewMemo.gen++
	assertOneCurrent(t, a, f.panes[2], "jump driven from outside the nav")

	// Folding the Panes section keeps the shown pane visible and marked.
	a.Shell.State = withMode(withFocus(a.State(), projectNavPrefix+"panes"), ModeNormal)
	a.viewMemo.gen++
	d.Keys("h")
	if a.projectCtrl().isNavSectionExpanded(f.proj.ID, "panes") {
		t.Fatal("h did not fold Panes")
	}
	assertOneCurrent(t, a, f.panes[2], "folded section")

	// Non-pane noun: open a document, move into the content, fold Documents.
	a.Shell.State = withFocus(a.State(), f.docs[1])
	a.viewMemo.gen++
	d.Keys("enter")
	if strings.HasPrefix(a.Focus(), projectNavPrefix) {
		t.Fatalf("enter on a document left focus in the nav: %q", a.Focus())
	}
	assertOneCurrent(t, a, f.docs[1], "document opened")
	a.projectCtrl().setNavSectionExpanded(f.proj.ID, "documents", false)
	a.viewMemo.gen++
	assertOneCurrent(t, a, f.docs[1], "document in a folded section")
}

// TestProjectNavRevealCurrentOptOut: with projects.navRevealCurrent off, a
// folded section stays folded and its header carries the mark instead.
func TestProjectNavRevealCurrentOptOut(t *testing.T) {
	f := setupNavCurrentFixture(t)
	a := f.app
	setSettingForTest(t, a, SetProjectsNavRevealCurrent, false)
	shown := f.target(8)
	a.Shell.State = a.openProjectChildPaneInPlace(a.State(), f.proj.ID, shown.Ref.ID, "", false)
	a.projectCtrl().setNavSectionExpanded(f.proj.ID, "panes", false)
	a.viewMemo.gen++
	assertOneCurrent(t, a, projectNavPrefix+"panes", "reveal off, folded")
}
