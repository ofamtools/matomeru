package data

import (
	"time"

	"ofam.dev/ochazuke/core"
)

// RelTrack is the lane-to-task relation ("this lane tracks that task"). The
// lane's "task" field is the canonical link; track relations exist in live
// data and are read as a fallback.
const RelTrack = "track"

// LaneState is where one lane of a task stands: enough to derive the task's
// running, review and done marks without loading the lane again.
type LaneState struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Pane      string    `json:"pane,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// LanesOfTask returns the lanes filed directly under a task by their "task"
// field.
func (s *Store) LanesOfTask(task core.Ref) ([]Record, error) { return s.lanesOfTask(task) }

// TaskLaneStates returns the state of every lane working on task: the lanes
// whose "task" field names it first, then the lanes that only track it. A
// lane linked both ways is listed once. Pane is the first pane claiming the
// lane.
func TaskLaneStates(s *Store, task core.Ref) ([]LaneState, error) {
	lanes, err := s.LanesOfTask(task)
	if err != nil {
		return nil, err
	}
	tracked, err := s.RelatedRecords(task, RelTrack, Incoming)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []LaneState
	for _, lane := range append(lanes, tracked...) {
		if lane.Kind != KindLane || seen[lane.ID] {
			continue
		}
		seen[lane.ID] = true
		state := LaneState{ID: lane.ID, Status: lane.Text("laneStatus"), UpdatedAt: lane.UpdatedAt}
		claims, err := s.Related(lane.Ref(), RelClaim, Outgoing)
		if err != nil {
			return nil, err
		}
		for _, claim := range claims {
			if claim.To.Kind == KindPane {
				state.Pane = claim.To.ID
				break
			}
		}
		out = append(out, state)
	}
	return out, nil
}
