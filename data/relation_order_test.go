package data

import (
	"errors"
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

// TestMoveRelation moves one relation among four siblings to each edge and
// back, checks the no-ops at the edges, takes a move back with Undo, and
// leaves another relation kind from the same record alone.
func TestMoveRelation(t *testing.T) {
	s := openTest(t)
	src := create(t, s, KindTask, map[string]any{"title": "source"})
	var rows []core.Ref
	for _, title := range []string{"a", "b", "c", "d"} {
		note := create(t, s, KindNote, map[string]any{"title": title})
		rows = append(rows, note.Ref())
		if _, _, err := s.Relate(RelateInput{From: src.Ref(), Kind: "list", To: note.Ref()}, agent); err != nil {
			t.Fatal(err)
		}
	}
	// A second relation kind on the same source, in the reverse order.
	for i := len(rows) - 1; i >= 0; i-- {
		if _, _, err := s.Relate(RelateInput{From: src.Ref(), Kind: "other", To: rows[i]}, agent); err != nil {
			t.Fatal(err)
		}
	}
	order := func(kind string) string {
		t.Helper()
		rels, err := s.Related(src.Ref(), kind, Outgoing)
		if err != nil {
			t.Fatal(err)
		}
		var out []byte
		for _, rel := range rels {
			out = append(out, "abcd"[slices.Index(rows, rel.To)])
		}
		return string(out)
	}
	move := func(to core.Ref, where string, position int) RelationMoveResult {
		t.Helper()
		res, err := s.MoveRelation(MoveRelationInput{From: src.Ref(), Kind: "list", To: to, Where: where, Position: position}, owner)
		if err != nil {
			t.Fatalf("MoveRelation %s: %v", where, err)
		}
		return res
	}
	a, b, c, d := rows[0], rows[1], rows[2], rows[3]

	steps := []struct {
		to       core.Ref
		where    string
		position int
		want     string
		moved    bool
	}{
		{c, RelationMoveUp, 0, "acbd", true},
		{a, RelationMoveDown, 0, "cabd", true},
		{d, RelationMoveTop, 0, "dcab", true},
		{d, RelationMoveBottom, 0, "cabd", true},
		{c, RelationMoveUp, 0, "cabd", false},     // already first
		{d, RelationMoveDown, 0, "cabd", false},   // already last
		{c, RelationMoveTop, 0, "cabd", false},    // already at the top
		{d, RelationMoveBottom, 0, "cabd", false}, // already at the bottom
		{b, "", 1, "bcad", true},                  // an explicit place
		{a, "", 99, "bcda", true},                 // clamped to the last place
	}
	for _, step := range steps {
		res := move(step.to, step.where, step.position)
		if got := order("list"); got != step.want || res.Moved != step.moved || res.Count != 4 {
			t.Fatalf("move %s %s %d: order %q moved %v count %d, want %q moved %v", step.to.ID, step.where, step.position, got, res.Moved, res.Count, step.want, step.moved)
		}
		if step.moved == (res.ChangeSet == nil) {
			t.Fatalf("move %s %s: change set %v with moved %v", step.to.ID, step.where, res.ChangeSet, res.Moved)
		}
	}
	if got := order("other"); got != "dcba" {
		t.Fatalf("the other relation kind changed: %q", got)
	}

	res := move(a, RelationMoveTop, 0)
	if got := order("list"); got != "abcd" || res.ChangeSet.Actor != owner || res.From != 4 || res.To != 1 {
		t.Fatalf("top: order %q, result %+v", got, res)
	}
	if _, err := s.Undo(res.ChangeSet.Number, owner); err != nil {
		t.Fatal(err)
	}
	if got := order("list"); got != "bcda" {
		t.Fatalf("after undo order = %q, want bcda", got)
	}
	rels, _ := s.Related(src.Ref(), "list", Outgoing)
	for i, rel := range rels {
		if rel.Position != i+1 {
			t.Fatalf("after undo positions = %+v", rels)
		}
	}

	if _, err := s.MoveRelation(MoveRelationInput{From: src.Ref(), Kind: "list", To: src.Ref(), Where: RelationMoveUp}, owner); !errors.Is(err, ErrNotFound) {
		t.Fatalf("moving a relation that does not exist: %v", err)
	}
	if _, err := s.MoveRelation(MoveRelationInput{From: src.Ref(), Kind: "list", To: a, Where: "sideways"}, owner); err == nil {
		t.Fatal("an unknown where moved the relation")
	}
}
