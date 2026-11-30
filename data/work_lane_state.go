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
// lane linked both ways is listed once, and an archived lane is never listed. Pane is the first pane claiming the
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
		if lane.Kind != KindLane || lane.ArchiveStatus != ArchiveActive || seen[lane.ID] {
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

// TaskLaneStatesFor batches TaskLaneStates for taskIDs. Nil selects all tasks;
// an empty, non-nil slice selects none. It loads lanes (including their local
// overrides) once and track/claim relations once, never querying per task or
// lane. Field links precede track links, with the same ordering, archive
// semantics and first claimed pane as TaskLaneStates.
func TaskLaneStatesFor(s *Store, taskIDs []string) (map[string][]LaneState, error) {
	out := emptyLaneStateMap(taskIDs)
	if taskIDs != nil && len(taskIDs) == 0 {
		return out, nil
	}
	lanes, err := s.Query(Query{Kind: KindLane, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	rels, err := queryRelations(s.db, "from_kind = ? AND ((kind = ? AND to_kind = ?) OR (kind = ? AND to_kind = ?))",
		KindLane, RelTrack, KindTask, RelClaim, KindPane)
	if err != nil {
		return nil, err
	}
	panes := firstClaimedPanes(rels)
	states := make(map[string]LaneState, len(lanes.Items))
	batch := laneStateBatch{out: out, restrict: taskIDs != nil, seen: map[string]map[string]bool{}}
	for _, lane := range lanes.Items {
		if lane.ArchiveStatus != ArchiveActive {
			continue
		}
		state := LaneState{ID: lane.ID, Status: lane.Text("laneStatus"), Pane: panes[lane.ID], UpdatedAt: lane.UpdatedAt}
		states[lane.ID] = state
		if task, ok := lane.RefField("task"); ok && task.Kind == KindTask {
			batch.add(task.ID, state)
		}
	}
	for _, rel := range rels {
		if state, exists := states[rel.From.ID]; exists && rel.Kind == RelTrack {
			batch.add(rel.To.ID, state)
		}
	}
	return out, nil
}

// firstClaimedPanes maps each lane to the first pane it claims.
func firstClaimedPanes(rels []Relation) map[string]string {
	panes := map[string]string{}
	for _, rel := range rels {
		if rel.Kind == RelClaim && panes[rel.From.ID] == "" {
			panes[rel.From.ID] = rel.To.ID
		}
	}
	return panes
}

// laneStateBatch appends each lane state once per task, optionally limited to
// the tasks already present in out.
type laneStateBatch struct {
	out      map[string][]LaneState
	restrict bool
	seen     map[string]map[string]bool
}

func (b *laneStateBatch) add(taskID string, state LaneState) {
	if _, wanted := b.out[taskID]; b.restrict && !wanted {
		return
	}
	if b.seen[taskID] == nil {
		b.seen[taskID] = map[string]bool{}
	}
	if !b.seen[taskID][state.ID] {
		b.seen[taskID][state.ID] = true
		b.out[taskID] = append(b.out[taskID], state)
	}
}

// emptyLaneStateMap returns a map with a nil entry for every requested task.
func emptyLaneStateMap(taskIDs []string) map[string][]LaneState {
	out := make(map[string][]LaneState, len(taskIDs))
	for _, id := range taskIDs {
		out[id] = nil
	}
	return out
}
