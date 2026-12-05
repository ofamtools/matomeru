package app

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// newRootsTestApp opens 2 Work over P > P1 > P1a and a second root Q.
func newRootsTestApp(t *testing.T) (*App, *Driver, map[string]*data.Record) {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	recs := map[string]*data.Record{}
	for i, row := range [][2]string{{"P", ""}, {"P1", "P"}, {"P1a", "P1"}, {"Q", ""}} {
		fields := map[string]any{"title": row[0], "workStatus": "todo", "order": int64(i + 1)}
		if row[1] != "" {
			fields["parent"] = recs[row[1]].Ref()
		}
		rec, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: fields}, User)
		if err != nil {
			t.Fatal(err)
		}
		recs[row[0]] = rec
	}
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	enableLegacyPagesForTest(a, SpacePanes)
	d := NewDriver(a, 120, 36)
	d.Keys("2")
	return a, d, recs
}

func refIDs(refs []core.Ref) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.ID
	}
	return out
}

func TestSelectionShapeRootsAndFlat(t *testing.T) {
	a, d, recs := newRootsTestApp(t)
	tm := a.trees.indexModel(workTable)
	a.syncTreeModel(tm, data.KindTask, workTable)
	tm.UnfoldAll()
	a.saveTreeFolded(data.KindTask, workTable, tm)
	tm.Marked = map[string]bool{recs["P"].ID: true, recs["P1a"].ID: true, recs["Q"].ID: true}
	roots := []string{recs["P"].ID, recs["Q"].ID}
	flat := []string{recs["P"].ID, recs["P1a"].ID, recs["Q"].ID}
	read := func(c core.Command) []string {
		t.Helper()
		refs, fromSel := a.targetRefs(a.State(), c)
		if !fromSel {
			t.Fatalf("%s: selection not read", c.ID)
		}
		return refIDs(refs)
	}

	// Nested marks: the verb declaring roots gets P and Q; an undeclared verb
	// and a binding's selection arg read every marked row.
	if got := read(core.Command{ID: CmdTaskAgentToggle}); !slices.Equal(got, roots) {
		t.Fatalf("task.agent.toggle (roots) = %v, want %v", got, roots)
	}
	if got := read(core.Command{ID: "record.archive"}); !slices.Equal(got, flat) {
		t.Fatalf("record.archive (flat) = %v, want %v", got, flat)
	}
	if got := read(core.Command{ID: CmdTaskAgentToggle, Args: map[string]any{argSelection: "flat"}}); !slices.Equal(got, flat) {
		t.Fatalf("selection arg flat = %v, want %v", got, flat)
	}

	// work.selectionShape overrides every verb's default, one value each.
	setSettingForTest(t, a, SetWorkSelectionShape, SelectionShapeRoots)
	if got := read(core.Command{ID: "record.archive"}); !slices.Equal(got, roots) {
		t.Fatalf("setting roots: record.archive = %v, want %v", got, roots)
	}
	setSettingForTest(t, a, SetWorkSelectionShape, SelectionShapeFlat)
	if got := read(core.Command{ID: CmdTaskAgentToggle}); !slices.Equal(got, flat) {
		t.Fatalf("setting flat: task.agent.toggle = %v, want %v", got, flat)
	}
	setSettingForTest(t, a, SetWorkSelectionShape, SelectionShapeVerb)

	// A mark plus a visual range: roots read both together. Q stays marked,
	// the range covers P and P1.
	tm.Marked = map[string]bool{recs["Q"].ID: true}
	tm.Select(recs["P"].ID)
	d.Keys("v", "j")
	if got := read(core.Command{ID: CmdTaskAgentToggle}); !slices.Equal(got, roots) {
		t.Fatalf("mark + range (roots) = %v, want %v", got, roots)
	}
	if got := read(core.Command{ID: "record.archive"}); !slices.Equal(got, []string{recs["P"].ID, recs["P1"].ID}) {
		t.Fatalf("mark + range (flat: the range) = %v, want [P P1]", got)
	}

	// w over that selection queues the two roots as ONE item led by P, with
	// their subtrees (queue.groupSelection one), and clears the range.
	d.Keys("w")
	if tm.VisualActive {
		t.Fatal("w left the visual range on")
	}
	for _, name := range []string{"P", "P1", "P1a", "Q"} {
		rec, _ := a.Store.Get(recs[name].Ref())
		lead, member := rec.RefField(data.FieldQueueItem)
		if !rec.Bool("forAgent") || member != (name != "P") || (member && lead.ID != recs["P"].ID) {
			t.Fatalf("after w: %s forAgent %v queueItem %v (status %q)", name, rec.Bool("forAgent"), lead, a.Status())
		}
	}
}
