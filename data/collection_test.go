package data

import (
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

// TestListMembersDepthAndCycles: a list's members are its member relations
// in position order; a nested list is one member at depth 1 and is opened
// at depth 0; a list holding itself (a cycle) is opened once.
func TestListMembersDepthAndCycles(t *testing.T) {
	s := openTest(t)
	outer := create(t, s, "list", map[string]any{"name": "outer"})
	inner := create(t, s, "list", map[string]any{})
	task := create(t, s, KindTask, map[string]any{"title": "t"})
	note := create(t, s, KindNote, map[string]any{"title": "n"})
	rel := func(from, to core.Ref) {
		t.Helper()
		if _, _, err := s.Relate(RelateInput{From: from, Kind: "member", To: to}, agent); err != nil {
			t.Fatal(err)
		}
	}
	rel(outer.Ref(), task.Ref())
	rel(outer.Ref(), inner.Ref())
	rel(inner.Ref(), note.Ref())
	rel(inner.Ref(), outer.Ref()) // a cycle
	direct, err := s.Members(outer.Ref(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := []core.Ref{task.Ref(), inner.Ref()}; !slices.Equal(direct, want) {
		t.Fatalf("depth 1 = %v, want %v", direct, want)
	}
	all, err := s.Members(outer.Ref(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := []core.Ref{task.Ref(), note.Ref()}; !slices.Equal(all, want) {
		t.Fatalf("depth 0 = %v, want %v", all, want)
	}
	over, err := s.OverRefs("list:"+outer.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := []core.Ref{task.Ref(), inner.Ref()}; !slices.Equal(over, want) {
		t.Fatalf("OverRefs(one list) = %v, want its members %v", over, want)
	}
	if over, _ = s.OverRefs([]any{"list:" + outer.ID, "note:" + note.ID}, 1); !slices.Equal(over, []core.Ref{outer.Ref(), note.Ref()}) {
		t.Fatalf("OverRefs(several) = %v, want them as they are", over)
	}
}

// TestMarkedListIsTheMarkRelation: the seeded Marked list's members are the
// marked records both ways: marking adds to it, adding to it marks, moving
// a member reorders the marks, and removing from it unmarks.
func TestMarkedListIsTheMarkRelation(t *testing.T) {
	s := openTest(t)
	if _, err := s.EnsureSeedRecords(agent); err != nil {
		t.Fatal(err)
	}
	marked := core.Ref{Kind: "list", ID: "marked"}
	if got := s.ResolveRefsFor([]core.Ref{WorkspaceRef}).Presentation(WorkspaceRef, FormChip); got.Label != "Workspace default" || got.Missing {
		t.Fatalf("the lists' membersOf reads %q (missing %v), want a plain workspace label", got.Label, got.Missing)
	}
	a := create(t, s, KindTask, map[string]any{"title": "a"})
	b := create(t, s, KindNote, map[string]any{"title": "b"})
	if _, err := s.Mark(a.Ref(), agent); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Relate(RelateInput{From: marked, Kind: "member", To: b.Ref()}, agent); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.IsMarked(b.Ref()); !ok {
		t.Fatal("adding to the Marked list did not mark the record")
	}
	members, err := s.Members(marked, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := []core.Ref{a.Ref(), b.Ref()}; !slices.Equal(members, want) {
		t.Fatalf("Marked members = %v, want %v", members, want)
	}
	if _, err := s.MoveRelation(MoveRelationInput{From: marked, Kind: "member", To: b.Ref(), Where: RelationMoveTop}, agent); err != nil {
		t.Fatal(err)
	}
	if members, _ = s.Members(marked, 1); !slices.Equal(members, []core.Ref{b.Ref(), a.Ref()}) {
		t.Fatalf("after move: %v", members)
	}
	if _, err := s.Unrelate(marked, "member", a.Ref(), agent); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.IsMarked(a.Ref()); ok {
		t.Fatal("removing from the Marked list did not unmark the record")
	}
	matches, err := s.RecordRelationMatches(*mustGet(t, s, marked))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].Ref != b.Ref() || matches[0].From != marked || matches[0].Kind != "member" {
		t.Fatalf("Show matches = %+v, want b as the Marked list's member", matches)
	}
}
