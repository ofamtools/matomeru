package data

import (
	"errors"
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestRetypeKeepsValuesAndAddsDefaults(t *testing.T) {
	s := openTest(t)
	note := create(t, s, KindNote, map[string]any{"title": "idea", "mood": "bright"})
	if _, _, err := s.Star(note.Ref(), owner); err != nil {
		t.Fatal(err)
	}
	res, cs, err := s.Retype(note.Ref(), KindTask, owner)
	if err != nil || cs == nil {
		t.Fatalf("Retype: %v %v", cs, err)
	}
	rec, err := s.Get(core.Ref{Kind: KindTask, ID: note.ID})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Text("title") != "idea" || rec.Text("mood") != "bright" || rec.StarStatus != StarStarred || !rec.CreatedAt.Equal(note.CreatedAt) {
		t.Fatalf("values not kept: %+v", rec)
	}
	if rec.Text("workStatus") != "todo" || !slices.Contains(res.Defaulted, "workStatus") {
		t.Fatalf("default not added: %+v, defaulted %v", rec.Fields, res.Defaulted)
	}
	if _, err := s.Get(note.Ref()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old identity still there: %v", err)
	}
	// A kind another source serves is no exception: the record moves.
	if _, _, err := s.Retype(rec.Ref(), "harness", owner); err != nil {
		t.Fatalf("retype into a served kind: %v", err)
	}
	if moved, err := s.Get(core.Ref{Kind: "harness", ID: note.ID}); err != nil || moved.Text("title") != "idea" {
		t.Fatalf("record not moved into the served kind: %+v, %v", moved, err)
	}
}

func TestRetypeMovesRelationsInboundRefsAndLinks(t *testing.T) {
	s := openTest(t)
	note := create(t, s, KindNote, map[string]any{"title": "n", "defaultDir": "/tmp/retype-wt"}).Ref()
	doc := create(t, s, KindDocument, map[string]any{"title": "plan"}).Ref()
	other := create(t, s, KindNote, map[string]any{"title": "o"}).Ref()
	lane := create(t, s, KindLane, map[string]any{"title": "l", "task": note, "refs": []any{note, doc}}).Ref()
	relate(t, s, note, RelPlan, doc)
	relate(t, s, other, RelAbout, note)

	res, _, err := s.Retype(note, KindTask, owner)
	if err != nil {
		t.Fatal(err)
	}
	task := core.Ref{Kind: KindTask, ID: note.ID}
	if res.Relations != 2 || res.Inbound != 1 {
		t.Fatalf("result %+v", res)
	}
	if !hasRelation(t, s, task, RelPlan, doc) || !hasRelation(t, s, other, RelAbout, task) || hasRelation(t, s, other, RelAbout, note) {
		t.Fatal("relations did not follow the record")
	}
	got, err := s.Get(lane)
	if err != nil {
		t.Fatal(err)
	}
	if ref, _ := AsRef(got.Fields["task"]); ref != task {
		t.Fatalf("inbound ref field = %v", got.Fields["task"])
	}
	if refs, _ := got.Fields["refs"].([]any); len(refs) != 2 {
		t.Fatalf("refs = %v", got.Fields["refs"])
	} else if ref, _ := AsRef(refs[0]); ref != task {
		t.Fatalf("ref in a list = %v", refs[0])
	}
	if rels, _ := s.Related(task, "worktree", Outgoing); len(rels) != 1 {
		t.Fatalf("the new kind's link rule did not run: %v", rels)
	}
	history, err := s.History(&task, 0)
	if err != nil || len(history) < 2 {
		t.Fatalf("history of the new identity: %d change sets, %v", len(history), err)
	}
}

func TestRetypeUndoRestoresOldKind(t *testing.T) {
	s := openTest(t)
	note := create(t, s, KindNote, map[string]any{"title": "n"}).Ref()
	doc := create(t, s, KindDocument, map[string]any{"title": "plan"}).Ref()
	lane := create(t, s, KindLane, map[string]any{"title": "l", "task": note}).Ref()
	relate(t, s, note, RelPlan, doc)

	_, cs, err := s.Retype(note, KindTask, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Undo(cs.Number, owner); err != nil {
		t.Fatal(err)
	}
	rec, err := s.Get(note)
	if err != nil {
		t.Fatalf("old kind not back: %v", err)
	}
	if _, has := rec.Fields["workStatus"]; has || rec.Text("title") != "n" {
		t.Fatalf("fields after undo: %v", rec.Fields)
	}
	if _, err := s.Get(core.Ref{Kind: KindTask, ID: note.ID}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("new identity left after undo: %v", err)
	}
	if !hasRelation(t, s, note, RelPlan, doc) {
		t.Fatal("relation not back")
	}
	got, _ := s.Get(lane)
	if ref, _ := AsRef(got.Fields["task"]); ref != note {
		t.Fatalf("inbound ref after undo = %v", got.Fields["task"])
	}
}
