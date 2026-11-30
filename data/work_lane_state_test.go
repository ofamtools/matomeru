package data

import (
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
