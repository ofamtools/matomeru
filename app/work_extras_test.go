package app

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/tree"
)

type extrasFixture struct {
	a                       *App
	d                       *Driver
	item, source            data.Record
	laneA, laneB, childLane data.Record
}

// newExtrasFixture: an item split from an archived original, with two lanes
// (lane A has a child lane, an agent's breakdown) and one note.
func newExtrasFixture(t *testing.T) extrasFixture {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	seed := core.Actor{Kind: "system", ID: "seed"}
	mk := func(kind string, fields map[string]any) data.Record {
		rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, seed)
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}
	source := mk(data.KindTask, map[string]any{"title": "Raw original"})
	parts, err := store.SplitTask(source.ID, []data.TaskSplitPart{{Title: "Refined item"}}, seed)
	if err != nil {
		t.Fatal(err)
	}
	item := parts[0]
	if _, _, err := store.Archive(source.Ref(), seed); err != nil {
		t.Fatal(err)
	}
	laneA := mk(data.KindLane, map[string]any{"title": "Lane A", "task": item.Ref(), "laneStatus": "running", "branch": "wu/a"})
	laneB := mk(data.KindLane, map[string]any{"title": "Lane B", "laneStatus": "review"})
	child := mk(data.KindLane, map[string]any{"title": "Child lane", "parentLane": laneA.Ref(), "laneStatus": "planned"})
	if _, _, err := store.Relate(data.RelateInput{From: laneB.Ref(), Kind: data.RelTrack, To: item.Ref()}, seed); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendTaskNote(data.AppendTaskNoteInput{TaskID: item.ID, Body: "Owner note", AuthorKind: "owner"}, seed); err != nil {
		t.Fatal(err)
	}
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	enableLegacyPagesForTest(a, SpacePanes)
	d := NewDriver(a, 140, 40)
	d.Keys("2")
	return extrasFixture{a: a, d: d, item: item, source: source, laneA: laneA, laneB: laneB, childLane: child}
}

// focus walks the Work tree with j (the way the owner moves) until id is
// focused, so the rendered view and its key facts follow.
func (f extrasFixture) focus(t *testing.T, id string) *tree.Model {
	t.Helper()
	tm := f.a.trees.workModel(data.KindTask)
	f.d.Keys("g", "g")
	for range 20 {
		if row, ok := tm.Focused(); ok && row.ID == id {
			return tm
		}
		f.d.Keys("j")
	}
	row, _ := tm.Focused()
	t.Fatalf("focus %s: stuck on %s", id, row.ID)
	return nil
}

func childRows(t *testing.T, tm *tree.Model, parentID string) []string {
	t.Helper()
	var out []string
	for _, row := range tm.Flatten() {
		if row.ParentID == parentID || (row.Depth > 0 && strings.HasPrefix(row.ID, "extra:")) {
			out = append(out, row.Node.Label)
		}
	}
	return out
}

func TestWorkExtrasDrawerRowsAndSettingOff(t *testing.T) {
	f := newExtrasFixture(t)
	f.focus(t, f.item.ID)
	tm := f.a.trees.workModel(data.KindTask)
	if row, _ := tm.Focused(); row.Node.Facts["extraLaneCount"] != 3 || row.Node.Facts["extraSourceCount"] != 1 {
		t.Fatalf("collapsed facts = %+v", row.Node.Facts)
	}
	if frame := f.d.Frame(); !strings.Contains(frame, "⎇3") || !strings.Contains(frame, "⤶1") {
		t.Fatalf("collapsed chip missing:\n%s", frame)
	}
	f.d.Keys("t")
	f.a.syncTreeModel(tm, data.KindTask, workTable)
	got := childRows(t, tm, f.item.ID)
	want := []string{"Lanes", "Lane A", "Child lane", "Lane B", "Notes", "[owner] Owner note", "Sources", "Raw original"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("extras rows = %q, want %q", got, want)
	}
	for _, row := range tm.Flatten() {
		if row.Node.Label == "Child lane" && !strings.Contains(row.ParentID, f.laneA.ID) {
			t.Fatalf("child lane parent = %s", row.ParentID)
		}
		if row.Node.Label == "Raw original" && (row.Node.Facts["lineage"] != "split" || row.Node.Tone != "muted") {
			t.Fatalf("source row = %+v", row.Node)
		}
	}

	setSettingForTest(t, f.a, SetWorkShowExtrasInline, false)
	f.a.applySettings()
	f.a.syncTreeModel(tm, data.KindTask, workTable)
	if got := childRows(t, tm, f.item.ID); !reflect.DeepEqual(got, []string{"[owner] Owner note"}) {
		t.Fatalf("setting off rows = %q, want notes only", got)
	}
}

func TestWorkExtrasEnterTargetsAndEditGuard(t *testing.T) {
	f := newExtrasFixture(t)
	f.focus(t, f.item.ID)
	f.d.Keys("t")
	sourceRow := "extra:" + f.item.ID + ":source:" + f.source.ID
	laneRow := "extra:" + f.item.ID + ":lane:" + f.laneB.ID

	// Edit and archive keys do not fire on an Extras row.
	f.focus(t, laneRow)
	f.d.Keys("d", "i")
	if lane, _ := f.a.Store.Get(f.laneB.Ref()); lane.IsArchived() || f.a.Mode() != ModeNormal {
		t.Fatalf("edit keys fired on an Extras row: archived=%v mode=%s", lane.IsArchived(), f.a.Mode())
	}

	// Enter on a source row opens the source record (archived included).
	f.focus(t, sourceRow)
	next := f.a.openWorkExtraRow(f.a.State(), mustFocused(t, f.a).Node)
	if vt := f.a.viewTabByID(next.ActivePage); vt == nil || vt.ref != f.source.Ref() {
		t.Fatalf("enter on a source row should show the source record, page %s", next.ActivePage)
	}
	// Enter (the key) on a lane row with no claimed pane opens the lane.
	f.a.Shell.State = f.a.openSpace(f.a.State(), SpaceWork)
	f.focus(t, laneRow)
	f.d.Keys("enter")
	if vt := f.a.viewTabByID(f.a.State().ActivePage); vt == nil || vt.ref != f.laneB.Ref() {
		t.Fatalf("enter on a lane row should open the lane, page %s", f.a.State().ActivePage)
	}
	// A lane with a claimed pane targets that pane.
	pane, _, err := f.a.Store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{"title": "Agent pane"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	nd := tree.Node{Facts: map[string]any{"workExtraKind": "lane", "paneID": pane.ID}, Ref: &core.Ref{Kind: data.KindLane, ID: f.laneB.ID}}
	if got := f.a.openWorkExtraRow(f.a.State(), nd); got.ActivePage == next.ActivePage || f.a.viewTabByID(got.ActivePage) != nil {
		t.Fatalf("enter on a claimed lane should open its pane, page %s", got.ActivePage)
	}
}

func mustFocused(t *testing.T, a *App) tree.VisibleRow {
	t.Helper()
	row, ok := a.trees.workModel(data.KindTask).Focused()
	if !ok {
		t.Fatal("no focused row")
	}
	return row
}

func TestWorkExtrasLoadOncePerRevision(t *testing.T) {
	f := newExtrasFixture(t)
	first := f.a.workExtras()
	if reflect.ValueOf(first).Pointer() != reflect.ValueOf(f.a.workExtras()).Pointer() {
		t.Fatal("extras should be loaded once per store revision")
	}
	if _, _, err := f.a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "x"}}, User); err != nil {
		t.Fatal(err)
	}
	if reflect.ValueOf(first).Pointer() == reflect.ValueOf(f.a.workExtras()).Pointer() {
		t.Fatal("a new revision should reload extras")
	}
}
