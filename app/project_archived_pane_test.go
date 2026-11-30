package app

import (
	"testing"
	"time"

	"ofam.dev/matomeru/data"
)

// TestProjectNavArchivedPaneLeavesStaleRailSeeds archives panes while the
// rail's group still holds their copies from before the archive: the Project
// nav follows the store in both modes, down to a project's only pane.
func TestProjectNavArchivedPaneLeavesStaleRailSeeds(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	create := func(kind string, fields map[string]any) *data.Record {
		t.Helper()
		rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	proj := create(data.KindTask, map[string]any{"title": "Apollo", "workStatus": "active"})
	first := create(data.KindPane, map[string]any{"title": "first", "task": proj.Ref()})
	last := create(data.KindPane, map[string]any{"title": "last", "task": proj.Ref()})

	now := time.Now().UTC()
	a, err := New(store, Options{FS: smokeFS(), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.panes.railGroupPanes = map[string][]data.Record{"Apollo": {*first, *last}}
	projRef := proj.Ref()

	check := func(step string, want int) {
		t.Helper()
		ws := a.collectProjectWorkspaceData("Apollo", &projRef)
		if len(ws.panes) != want {
			t.Fatalf("%s: workspace panes = %d, want %d", step, len(ws.panes), want)
		}
		if nodes, _ := a.buildProjectNavChildren(ws, "panes", "", true, false); len(nodes) != want {
			t.Fatalf("%s: sections nav panes = %d, want %d", step, len(nodes), want)
		}
		if part := a.partitionWorkspaceByPane(ws); len(part.panes) != want {
			t.Fatalf("%s: by-pane nav panes = %d, want %d", step, len(part.panes), want)
		}
		_, key := a.makeProjectDurableKey("Apollo", &projRef)
		if ent := a.projectTabUnreadEntry(proj.ID, "Apollo", key); len(ent.panes) != want {
			t.Fatalf("%s: tab unread panes = %d, want %d", step, len(ent.panes), want)
		}
	}
	archive := func(ref *data.Record) {
		t.Helper()
		if _, _, err := store.Archive(ref.Ref(), User); err != nil {
			t.Fatal(err)
		}
	}

	check("before archive", 2)
	archive(first)
	check("one archived", 1)
	archive(last)
	check("only pane archived", 0)

	a.nav.showArchived = true
	check("archived shown", 2)
}
