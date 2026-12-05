package data

import (
	"testing"
	"time"

	"ofam.dev/ochazuke/core"
)

// A task's lanes come oldest first, at the top and under each lane, whatever
// order they were written in: a new lane lands last.
func TestWorkExtrasLanesOldestFirst(t *testing.T) {
	s := openTest(t)
	actor := core.Actor{Kind: "system", ID: "seed"}
	mk := func(kind string, fields map[string]any) Record {
		t.Helper()
		rec, _, err := s.Create(CreateInput{Kind: kind, Fields: fields}, actor)
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}
	task := mk(KindTask, map[string]any{"title": "Item"})
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(rec Record, minutes int) {
		t.Helper()
		if _, _, err := s.ApplyProps(rec.Ref(), map[string]any{ColCreatedAt: base.Add(time.Duration(minutes) * time.Minute)}, actor); err != nil {
			t.Fatal(err)
		}
	}
	// Written newest first; createdAt then says the true order.
	late := mk(KindLane, map[string]any{"title": "late", "task": task.Ref()})
	early := mk(KindLane, map[string]any{"title": "early", "task": task.Ref()})
	c3 := mk(KindLane, map[string]any{"title": "c3", "parentLane": early.Ref()})
	c1 := mk(KindLane, map[string]any{"title": "c1", "parentLane": early.Ref()})
	c2 := mk(KindLane, map[string]any{"title": "c2", "parentLane": early.Ref()})
	at(early, 1)
	at(late, 2)
	at(c1, 3)
	at(c2, 4)
	at(c3, 5)

	titles := func() []string {
		t.Helper()
		all, err := WorkExtrasFor(s)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, l := range all[task.ID].Lanes {
			out = append(out, l.Title)
			for _, c := range l.Children {
				out = append(out, l.Title+"/"+c.Title)
			}
		}
		return out
	}
	want := []string{"early", "early/c1", "early/c2", "early/c3", "late"}
	if got := titles(); !equalStrings(got, want) {
		t.Fatalf("lanes = %q, want %q", got, want)
	}
	c4 := mk(KindLane, map[string]any{"title": "c4", "parentLane": early.Ref()})
	at(c4, 6)
	want = []string{"early", "early/c1", "early/c2", "early/c3", "early/c4", "late"}
	if got := titles(); !equalStrings(got, want) {
		t.Fatalf("after a new child lane: lanes = %q, want %q", got, want)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
