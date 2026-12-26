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

// A lane linked to several tasks of one branch shows only on the child-most
// of them, and a parent task never pulls in a child lane a descendant owns.
func TestWorkExtrasChildMostTaskOwnerWins(t *testing.T) {
	s := openTest(t)
	task := func(title string, parent *Record) *Record {
		fields := map[string]any{"title": title}
		if parent != nil {
			fields["parent"] = parent.Ref()
		}
		return create(t, s, KindTask, fields)
	}
	lane := func(title string, parentLane *Record, tasks ...*Record) *Record {
		t.Helper()
		fields := map[string]any{"title": title}
		if parentLane != nil {
			fields["parentLane"] = parentLane.Ref()
		}
		rec := create(t, s, KindLane, fields)
		for _, tk := range tasks {
			if _, _, err := s.Relate(RelateInput{From: rec.Ref(), Kind: RelTrack, To: tk.Ref()}, owner); err != nil {
				t.Fatal(err)
			}
		}
		return rec
	}
	root := task("root", nil)
	mid := task("mid", root)
	leaf := task("leaf", mid)
	sibling := task("sibling", root)
	cycA := task("cycA", nil)
	cycB := task("cycB", cycA)
	if _, _, err := s.ApplyProps(cycA.Ref(), map[string]any{"parent": cycB.Ref()}, owner); err != nil {
		t.Fatal(err)
	}

	lane("chain3", nil, root, mid, leaf)
	lane("chain2", nil, root, mid)
	lane("branches", nil, root, leaf, sibling)
	lp := lane("Lp", nil, root)
	lc := lane("Lc", lp, mid)
	lane("Lg", lc)
	lane("Lu", lp)
	lane("cycle", nil, cycA, cycB)

	all, err := WorkExtrasFor(s)
	if err != nil {
		t.Fatal(err)
	}
	var flatten func(prefix string, lanes []WorkExtraLane) []string
	flatten = func(prefix string, lanes []WorkExtraLane) []string {
		var out []string
		for _, l := range lanes {
			out = append(out, prefix+l.Title)
			out = append(out, flatten(prefix+l.Title+"/", l.Children)...)
		}
		return out
	}
	for _, c := range []struct {
		task *Record
		want []string
	}{
		{root, []string{"Lp", "Lp/Lu"}},
		{mid, []string{"chain2", "Lc", "Lc/Lg"}},
		{leaf, []string{"chain3", "branches"}},
		{sibling, []string{"branches"}},
		{cycA, []string{"cycle"}},
		{cycB, []string{"cycle"}},
	} {
		if got := flatten("", all[c.task.ID].Lanes); !equalStrings(got, c.want) {
			t.Errorf("%s lanes = %q, want %q", c.task.Text("title"), got, c.want)
		}
	}
}
