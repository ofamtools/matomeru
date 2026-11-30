package data

import (
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

func relate(t *testing.T, s *Store, from core.Ref, kind string, to core.Ref) {
	t.Helper()
	if _, _, err := s.Relate(RelateInput{From: from, Kind: kind, To: to}, owner); err != nil {
		t.Fatalf("Relate %s -%s-> %s: %v", RefText(from), kind, RefText(to), err)
	}
}

func hasRelation(t *testing.T, s *Store, from core.Ref, kind string, to core.Ref) bool {
	t.Helper()
	rel, err := findRelation(s.db, from, kind, to)
	if err != nil {
		t.Fatal(err)
	}
	return rel != nil
}

func TestInheritFromCopiesBothDirectionsAndUndoes(t *testing.T) {
	s := openTest(t)
	src := create(t, s, KindLane, map[string]any{"title": "src"}).Ref()
	dst := create(t, s, KindLane, map[string]any{"title": "dst"}).Ref()
	doc := create(t, s, KindDocument, map[string]any{"title": "plan"}).Ref()
	note := create(t, s, KindNote, map[string]any{"title": "n"}).Ref()
	old := create(t, s, KindLane, map[string]any{"title": "old"}).Ref()
	relate(t, s, src, RelPlan, doc)
	relate(t, s, note, RelAbout, src)
	relate(t, s, src, RelDerivedFrom, old) // lineage: left out by default
	relate(t, s, src, RelRelated, dst)     // points at the target: skipped
	relate(t, s, dst, RelPlan, doc)        // already there: skipped

	res, cs, err := s.InheritFrom(dst, src, InheritOptions{}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != 1 || res.Skipped != 1 || cs == nil {
		t.Fatalf("result %+v, change set %v", res, cs)
	}
	if !hasRelation(t, s, note, RelAbout, dst) || hasRelation(t, s, dst, RelDerivedFrom, old) {
		t.Fatal("incoming relation not copied, or lineage copied")
	}
	// relate stays untouched: the source keeps its relations.
	if !hasRelation(t, s, note, RelAbout, src) {
		t.Fatal("source lost a relation")
	}
	again, cs2, err := s.InheritFrom(dst, src, InheritOptions{}, owner)
	if err != nil || cs2 != nil || again.Copied != 0 || again.Skipped != 2 {
		t.Fatalf("second run %+v %v %v", again, cs2, err)
	}
	if _, err := s.Undo(cs.Number, owner); err != nil {
		t.Fatal(err)
	}
	if hasRelation(t, s, note, RelAbout, dst) {
		t.Fatal("undo left the copied relation")
	}
}

func TestInheritFromOptions(t *testing.T) {
	s := openTest(t)
	task := create(t, s, KindTask, map[string]any{"title": "t"}).Ref()
	parent := create(t, s, KindLane, map[string]any{"title": "p"}).Ref()
	src := create(t, s, KindLane, map[string]any{"title": "src", "task": map[string]any{"kind": KindTask, "id": task.ID}, "parentLane": map[string]any{"kind": KindLane, "id": parent.ID}}).Ref()
	dst := create(t, s, KindLane, map[string]any{"title": "dst"}).Ref()
	a := create(t, s, KindDocument, map[string]any{"title": "a"}).Ref()
	b := create(t, s, KindDocument, map[string]any{"title": "b"}).Ref()
	note := create(t, s, KindNote, map[string]any{"title": "n"}).Ref()
	relate(t, s, src, RelPlan, a)
	relate(t, s, a, RelRelated, b)
	relate(t, s, note, RelAbout, src)

	res, _, err := s.InheritFrom(dst, src, InheritOptions{Direction: "out", Kinds: []string{RelPlan, RelRelated}, IncludeRefs: true, Recursive: true}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != 2 || !hasRelation(t, s, dst, RelPlan, a) || !hasRelation(t, s, dst, RelRelated, b) {
		t.Fatalf("recursive out copy: %+v", res)
	}
	if hasRelation(t, s, note, RelAbout, dst) {
		t.Fatal("direction out copied an incoming relation")
	}
	if !slices.Equal(res.RefsCopied, []string{"task"}) {
		t.Fatalf("refs copied %v, want [task] (parentLane is hierarchy)", res.RefsCopied)
	}
	got, _ := s.Get(dst)
	if ref, _ := AsRef(got.Fields["task"]); ref != task {
		t.Fatalf("task = %v", got.Fields["task"])
	}
	if _, set := AsRef(got.Fields["parentLane"]); set {
		t.Fatal("parentLane copied")
	}

	if res, cs, err := s.InheritFrom(dst, dst, InheritOptions{}, owner); err != nil || cs != nil || res.Copied != 0 {
		t.Fatalf("self inherit: %+v %v %v", res, cs, err)
	}
	if _, _, err := s.InheritFrom(dst, core.Ref{Kind: KindLane, ID: "nope"}, InheritOptions{}, owner); err == nil {
		t.Fatal("missing source accepted")
	}
	if _, _, err := s.InheritFrom(dst, src, InheritOptions{Direction: "sideways"}, owner); err == nil {
		t.Fatal("bad direction accepted")
	}
}
