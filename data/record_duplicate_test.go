package data

import (
	"errors"
	"testing"

	"ofam.dev/ochazuke/core"
)

// A duplicate copies the values and, by the relations argument, the
// outgoing relations (default), every relation or none; one undo removes
// the copy and its relations.
func TestDuplicateCopiesValuesAndRelations(t *testing.T) {
	s := openTest(t)
	task := create(t, s, KindTask, map[string]any{"title": "ship", "mood": "bright"}).Ref()
	doc := create(t, s, KindDocument, map[string]any{"title": "plan"}).Ref()
	note := create(t, s, KindNote, map[string]any{"title": "n"}).Ref()
	relate(t, s, task, RelPlan, doc)
	relate(t, s, note, RelAbout, task)

	count := func(ref core.Ref, dir RelationDir) int {
		rels, err := s.Related(ref, "", dir)
		if err != nil {
			t.Fatal(err)
		}
		return len(rels)
	}
	for _, c := range []struct {
		which    string
		out, inc int
	}{{"", 1, 0}, {DuplicateRelationsAll, 1, 1}, {DuplicateRelationsNone, 0, 0}} {
		res, cs, err := s.Duplicate(DuplicateInput{Ref: task, Relations: c.which}, owner)
		if err != nil || cs == nil {
			t.Fatalf("%q: Duplicate: %v %v", c.which, cs, err)
		}
		copied, err := s.Get(res.To)
		if err != nil || res.To == task || copied.Text("title") != "ship" || copied.Text("mood") != "bright" {
			t.Fatalf("%q: copy %+v, %v", c.which, copied, err)
		}
		if got := count(res.To, Outgoing); got != c.out {
			t.Errorf("%q: %d outgoing relations, want %d", c.which, got, c.out)
		}
		if got := count(res.To, Incoming); got != c.inc {
			t.Errorf("%q: %d incoming relations, want %d", c.which, got, c.inc)
		}
		if _, err := s.Undo(cs.Number, owner); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Get(res.To); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%q: undo left the copy: %v", c.which, err)
		}
	}
	if got := count(task, Both); got != 2 {
		t.Fatalf("the original's relations changed: %d", got)
	}
}
