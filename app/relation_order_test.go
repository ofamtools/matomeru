package app

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// TestRelationMoveKeys moves a relation section's row on a Show page with
// K, J, g { and g }: the relation's place changes in the store and the focus
// stays on the moved row.
func TestRelationMoveKeys(t *testing.T) {
	a, d := demo(t)
	owner := mkRec(t, a, data.KindTask, map[string]any{"title": "list owner"})
	var notes []core.Ref
	for _, title := range []string{"a", "b", "c", "d"} {
		n := mkRec(t, a, data.KindNote, map[string]any{"title": "member " + title})
		notes = append(notes, n.Ref())
		if _, _, err := a.Store.Relate(data.RelateInput{From: owner.Ref(), Kind: "follows", To: n.Ref()}, User); err != nil {
			t.Fatal(err)
		}
	}
	order := func() []core.Ref {
		t.Helper()
		rels, err := a.Store.Related(owner.Ref(), "follows", data.Outgoing)
		if err != nil {
			t.Fatal(err)
		}
		var out []core.Ref
		for _, rel := range rels {
			out = append(out, rel.To)
		}
		return out
	}
	rowID := func(ref core.Ref) string { return "show.sec.rel.follows.out." + data.RefText(ref) }

	browseTo(t, a, d, owner)
	d.Keys("E")
	for i := 0; i < 80 && a.Focus() != rowID(notes[2]); i++ {
		d.Keys("j")
	}
	if a.Focus() != rowID(notes[2]) {
		t.Fatalf("could not focus the third follows row (landed on %q)", a.Focus())
	}
	focusedFacts := func() map[string]any {
		root := a.View(a.State())
		if n := root.Find(a.Focus()); n != nil {
			return n.Facts
		}
		return nil
	}
	if f := focusedFacts(); f["relationIndex"] != 3 || f["relationCount"] != 4 || f["relationFirst"] != false || f["relationName"] != "follows" {
		t.Fatalf("relation row facts = %v", f)
	}

	a0, b0, c0, d0 := notes[0], notes[1], notes[2], notes[3]
	steps := []struct {
		keys []string
		want []core.Ref
	}{
		{[]string{"K"}, []core.Ref{a0, c0, b0, d0}},
		{[]string{"g", "{"}, []core.Ref{c0, a0, b0, d0}},
		{[]string{"K"}, []core.Ref{c0, a0, b0, d0}}, // already first
		{[]string{"g", "}"}, []core.Ref{a0, b0, d0, c0}},
		{[]string{"J"}, []core.Ref{a0, b0, d0, c0}}, // already last
		{[]string{"K"}, []core.Ref{a0, b0, c0, d0}},
	}
	for _, step := range steps {
		d.Keys(step.keys...)
		if got := order(); !slices.Equal(got, step.want) {
			t.Fatalf("%v: order %v, want %v (status %q)", step.keys, got, step.want, a.Status())
		}
		if a.Focus() != rowID(c0) {
			t.Fatalf("%v: focus %q left the moved row", step.keys, a.Focus())
		}
	}
	if f := focusedFacts(); f["relationIndex"] != 3 || f["relationLast"] != false {
		t.Fatalf("after the moves the row is not redrawn at its place: %v", f)
	}
}
