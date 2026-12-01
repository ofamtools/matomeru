package data

import (
	"errors"
	"testing"

	"ofam.dev/ochazuke/core"
)

var selOwner = core.Actor{Kind: "user", ID: "owner"}

// selectiveFixture: change set A sets title and notes on one task, then a
// later change set B sets the title again.
func selectiveFixture(t *testing.T) (*Store, core.Ref, int64) {
	t.Helper()
	s := openTest(t)
	rec := create(t, s, KindTask, map[string]any{"title": "first"})
	_, a, err := s.Patch(PatchInput{Ref: rec.Ref(), Fields: map[string]any{"title": "second", "notes": "added"}}, selOwner)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Patch(PatchInput{Ref: rec.Ref(), Fields: map[string]any{"title": "third"}}, selOwner); err != nil {
		t.Fatal(err)
	}
	return s, rec.Ref(), a.Number
}

func TestUndoChangeSetWithRules(t *testing.T) {
	cases := []struct {
		onLater   string
		wantTitle string
		wantNotes any
		wantKept  int
		wantErr   error
	}{
		{UndoOnLaterKeep, "third", nil, 1, nil},
		{UndoOnLaterOverwrite, "first", nil, 0, nil},
		{UndoOnLaterRefuse, "third", "added", 0, ErrUndoConflict},
	}
	for _, tc := range cases {
		t.Run(tc.onLater, func(t *testing.T) {
			s, ref, a := selectiveFixture(t)
			res, err := s.UndoChangeSetWith(a, selOwner, tc.onLater)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			got, _ := s.Get(ref)
			if got.Text("title") != tc.wantTitle || got.Fields["notes"] != tc.wantNotes {
				t.Fatalf("title %q notes %v, want %q %v", got.Text("title"), got.Fields["notes"], tc.wantTitle, tc.wantNotes)
			}
			if len(res.Kept) != tc.wantKept {
				t.Fatalf("kept = %+v, want %d", res.Kept, tc.wantKept)
			}
			if tc.wantKept > 0 {
				k := res.Kept[0]
				if k.Kind != ConflictKept || k.Field != "title" || k.Expected != "first" || k.Actual != "third" {
					t.Fatalf("kept conflict = %+v", k)
				}
				if len(res.ChangeSet.Conflicts) != 1 || res.ChangeSet.UndoOf != a {
					t.Fatalf("undo change set = %+v", res.ChangeSet)
				}
			}
		})
	}
}

// A redo after a partial undo re-applies only what the undo took back.
func TestRedoAfterPartialUndo(t *testing.T) {
	s, ref, a := selectiveFixture(t)
	if _, err := s.UndoChangeSetWith(a, selOwner, UndoOnLaterKeep); err != nil {
		t.Fatal(err)
	}
	res, err := s.RedoChangeSetWith(a, selOwner, UndoOnLaterKeep)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ref)
	if got.Text("title") != "third" || got.Fields["notes"] != "added" || len(res.Kept) != 0 {
		t.Fatalf("after redo: title %q notes %v kept %+v", got.Text("title"), got.Fields["notes"], res.Kept)
	}
	if len(res.ChangeSet.Changes) != 1 || res.ChangeSet.Changes[0].Field != "notes" {
		t.Fatalf("redo changes = %+v", res.ChangeSet.Changes)
	}
}

// UndoTo takes back the entry and every later one of the same actor.
func TestUndoTo(t *testing.T) {
	s, ref, a := selectiveFixture(t)
	other := core.Actor{Kind: "agent", ID: "x"}
	if _, _, err := s.Patch(PatchInput{Ref: ref, Fields: map[string]any{"owner": "agent"}}, other); err != nil {
		t.Fatal(err)
	}
	res, err := s.UndoTo(a, selOwner, UndoOnLaterKeep)
	if err != nil || len(res) != 2 {
		t.Fatalf("UndoTo = %d results, %v", len(res), err)
	}
	got, _ := s.Get(ref)
	if got.Text("title") != "first" || got.Fields["notes"] != nil || got.Text("owner") != "agent" {
		t.Fatalf("after UndoTo: %+v", got.Fields)
	}
}
