package app

import (
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
)

// ctrl+a z inside a Project Portal child pane hides the Project Nav rail and
// the Pages column, and the second press brings both back, with the mode and
// the focus untouched.
func TestProjectPortalZoomHidesNavAndPages(t *testing.T) {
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
	proj := mk(data.KindTask, map[string]any{"title": "Portal Zoom Project", "workStatus": "active", "defaultDir": "/tmp/portal-zoom"})
	pane := mk(data.KindPane, map[string]any{"title": "claude: zoom-worker", "harness": "claude", "task": proj.Ref(), "cwd": "/tmp/portal-zoom", "runStatus": "running"})

	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	d := NewDriver(a, 165, 36)

	a.ensureProjectTabOpen(proj.ID)
	a.Shell.State = a.openSpace(a.State(), projectTabID(proj.ID))
	a.Shell.State = withFocus(a.State(), projectNavPrefix+"panes")
	a.viewMemo.gen++
	d.Keys("l")
	a.Shell.State = withFocus(a.State(), projectNavNodePrefix+"panes."+pane.ID)
	a.viewMemo.gen++
	_ = d.Frame()
	d.Keys("l")
	a.Shell.State = withFocus(a.State(), tocPrefix+views.ScreenPageID)
	a.viewMemo.gen++
	d.Keys("l")
	if a.Focus() != siteScreen || a.Mode() != ModeTerminal || a.activeChildPaneID(a.State()) != pane.ID {
		t.Fatalf("setup: focus %q mode %q child %q", a.Focus(), a.Mode(), a.activeChildPaneID(a.State()))
	}
	chrome := func() (nav, pages bool) {
		return findNode(a, views.ProjectNavID) != nil, findNode(a, views.SiteTOCID) != nil
	}
	if nav, pages := chrome(); !nav || !pages || !strings.Contains(d.Frame(), "Pages") {
		t.Fatalf("before zoom: nav %v pages %v", nav, pages)
	}

	d.Keys("ctrl+a", "z")
	frame := d.Frame()
	if nav, pages := chrome(); !a.panes.zoom || nav || pages || strings.Contains(frame, "Pages") || strings.Contains(frame, "WORKSPACE") || !strings.Contains(frame, "zoomed") {
		t.Fatalf("zoomed: zoom %v nav %v pages %v:\n%s", a.panes.zoom, nav, pages, frame)
	}
	if a.Focus() != siteScreen || a.Mode() != ModeTerminal || a.activeChildPaneID(a.State()) != pane.ID || findNode(a, siteScreen) == nil {
		t.Fatalf("zoomed: focus %q mode %q child %q", a.Focus(), a.Mode(), a.activeChildPaneID(a.State()))
	}

	d.Keys("ctrl+a", "z")
	if nav, pages := chrome(); a.panes.zoom || !nav || !pages || !strings.Contains(d.Frame(), "Pages") {
		t.Fatalf("unzoomed: zoom %v nav %v pages %v:\n%s", a.panes.zoom, nav, pages, d.Frame())
	}
	if a.Focus() != siteScreen || a.Mode() != ModeTerminal {
		t.Fatalf("unzoomed: focus %q mode %q", a.Focus(), a.Mode())
	}

	// Leaving the pane drops the zoom, so the nav is there to land on.
	d.Keys("ctrl+a", "z", "ctrl+a", "d")
	if nav, pages := chrome(); a.panes.zoom || a.Mode() != ModeNormal || !nav || !pages {
		t.Fatalf("detach: zoom %v mode %q nav %v pages %v", a.panes.zoom, a.Mode(), nav, pages)
	}
}
