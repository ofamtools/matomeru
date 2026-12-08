package data

import (
	"reflect"
	"testing"

	"ofam.dev/ochazuke/core"
)

func TestTaskLaneStatesReadsFieldAndTrackOnce(t *testing.T) {
	s := openTest(t)
	task := create(t, s, KindTask, map[string]any{"title": "Ship it"})
	pane := core.Ref{Kind: KindPane, ID: "pane-1"}
	both := create(t, s, KindLane, map[string]any{"title": "Field and track", "laneStatus": "running", "task": task.Ref()})
	tracked := create(t, s, KindLane, map[string]any{"title": "Track only", "laneStatus": "review"})
	create(t, s, KindLane, map[string]any{"title": "Unrelated", "laneStatus": "running"})
	for _, link := range []RelateInput{
		{From: both.Ref(), Kind: RelTrack, To: task.Ref()},
		{From: tracked.Ref(), Kind: RelTrack, To: task.Ref()},
		{From: both.Ref(), Kind: RelClaim, To: pane},
	} {
		if _, _, err := s.Relate(link, owner); err != nil {
			t.Fatal(err)
		}
	}
	states, err := TaskLaneStates(s, task.Ref())
	if err != nil || len(states) != 2 {
		t.Fatalf("TaskLaneStates = %+v %v, want 2 lanes", states, err)
	}
	if states[0].ID != both.ID || states[0].Status != "running" || states[0].Pane != pane.ID || states[0].UpdatedAt.IsZero() {
		t.Errorf("lane by task field = %+v", states[0])
	}
	if states[1].ID != tracked.ID || states[1].Status != "review" || states[1].Pane != "" {
		t.Errorf("track-only lane = %+v", states[1])
	}
}

func TestTaskLaneStatesForMatchesIndividual(t *testing.T) {
	s := openTest(t)
	a := create(t, s, KindTask, map[string]any{"title": "A"})
	b := create(t, s, KindTask, map[string]any{"title": "B"})
	field := create(t, s, KindLane, map[string]any{"title": "Field", "task": a.Ref(), "laneStatus": "running"})
	tracked := create(t, s, KindLane, map[string]any{"title": "Tracked", "laneStatus": "review"})
	archived := create(t, s, KindLane, map[string]any{"title": "Archived", "task": a.Ref(), "laneStatus": "done"})
	archivedTrack := create(t, s, KindLane, map[string]any{"title": "ArchivedTrack", "laneStatus": "running"})
	overridden := create(t, s, KindLane, map[string]any{"title": "Override", "task": b.Ref(), "laneStatus": "planned"})
	for _, link := range []RelateInput{
		{From: field.Ref(), Kind: RelTrack, To: a.Ref()},
		{From: tracked.Ref(), Kind: RelTrack, To: a.Ref(), Position: 2},
		{From: tracked.Ref(), Kind: RelTrack, To: b.Ref()},
		{From: archived.Ref(), Kind: RelTrack, To: b.Ref()},
		{From: archivedTrack.Ref(), Kind: RelTrack, To: a.Ref()},
		{From: core.Ref{Kind: KindLane, ID: "missing"}, Kind: RelTrack, To: a.Ref()},
		{From: field.Ref(), Kind: RelClaim, To: core.Ref{Kind: KindPane, ID: "second"}, Position: 2},
		{From: field.Ref(), Kind: RelClaim, To: core.Ref{Kind: KindPane, ID: "first"}, Position: 1},
	} {
		if _, _, err := s.Relate(link, owner); err != nil {
			t.Fatal(err)
		}
	}
	for _, lane := range []*Record{archived, archivedTrack} {
		if _, _, err := s.Archive(lane.Ref(), owner); err != nil {
			t.Fatal(err)
		}
	}
	for field, value := range map[string]any{"task": a.Ref(), "laneStatus": "review"} {
		if _, _, err := s.SetLocalOverride(overridden.Ref(), field, value, owner); err != nil {
			t.Fatal(err)
		}
	}
	ids := []string{a.ID, b.ID, "no-lanes"}
	got, err := TaskLaneStates(s, a.Ref())
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range got {
		if st.ID == archivedTrack.ID || st.ID == archived.ID {
			t.Errorf("archived lane %s listed for task a", st.ID)
		}
	}
	for _, selection := range [][]string{ids, nil, {a.ID, a.ID}, {}} {
		batch, err := TaskLaneStatesFor(s, selection)
		if err != nil {
			t.Fatal(err)
		}
		check := selection
		if selection == nil {
			check = ids
		}
		for _, id := range check {
			want, err := TaskLaneStates(s, core.Ref{Kind: KindTask, ID: id})
			if err != nil || !reflect.DeepEqual(batch[id], want) {
				t.Errorf("task %s: batch = %+v, individual = %+v (%v)", id, batch[id], want, err)
			}
		}
		if len(selection) == 0 && selection != nil && len(batch) != 0 {
			t.Fatalf("empty selection returned %v", batch)
		}
		if len(selection) == 2 && len(batch) != 1 {
			t.Fatalf("single-task selection returned %v", batch)
		}
	}
}

// A lane a descendant task also owns is not a lane of the parent or
// grandparent task, whether linked by the task field or by track, single or
// batched.
func TestTaskLaneStatesChildMostOwnerWins(t *testing.T) {
	s := openTest(t)
	root := create(t, s, KindTask, map[string]any{"title": "root"})
	mid := create(t, s, KindTask, map[string]any{"title": "mid", "parent": root.Ref()})
	leaf := create(t, s, KindTask, map[string]any{"title": "leaf", "parent": mid.Ref()})
	fieldTrack := create(t, s, KindLane, map[string]any{"title": "field root, track leaf", "laneStatus": "running", "task": root.Ref()})
	trackTrack := create(t, s, KindLane, map[string]any{"title": "track root and mid", "laneStatus": "review"})
	own := create(t, s, KindLane, map[string]any{"title": "root only", "laneStatus": "done", "task": root.Ref()})
	for _, link := range []RelateInput{
		{From: fieldTrack.Ref(), Kind: RelTrack, To: leaf.Ref()},
		{From: trackTrack.Ref(), Kind: RelTrack, To: root.Ref()},
		{From: trackTrack.Ref(), Kind: RelTrack, To: mid.Ref()},
	} {
		if _, _, err := s.Relate(link, owner); err != nil {
			t.Fatal(err)
		}
	}
	batch, err := TaskLaneStatesFor(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		task *Record
		want []string
	}{
		{root, []string{own.ID}},
		{mid, []string{trackTrack.ID}},
		{leaf, []string{fieldTrack.ID}},
	} {
		single, err := TaskLaneStates(s, c.task.Ref())
		if err != nil {
			t.Fatal(err)
		}
		for name, states := range map[string][]LaneState{"single": single, "batch": batch[c.task.ID]} {
			var got []string
			for _, st := range states {
				got = append(got, st.ID)
			}
			if !equalStrings(got, c.want) {
				t.Errorf("%s %s lanes = %q, want %q", name, c.task.Text("title"), got, c.want)
			}
		}
	}
}
