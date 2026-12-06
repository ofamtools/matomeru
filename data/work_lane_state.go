package data

import (
	"slices"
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
// lane linked both ways is listed once, and an archived lane is never listed. A lane a
// descendant task also owns is not listed: the child-most owner wins. Pane is
// the first pane claiming the lane.
func TaskLaneStates(s *Store, task core.Ref) ([]LaneState, error) {
	out, err := TaskLaneStatesFor(s, []string{task.ID})
	if err != nil {
		return nil, err
	}
	return out[task.ID], nil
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
	owners, _, err := childMostLaneTasks(s, lanes.Items, rels)
	if err != nil {
		return nil, err
	}
	owns := func(laneID, taskID string) bool { return slices.Contains(owners[laneID], taskID) }
	batch := laneStateBatch{out: out, restrict: taskIDs != nil, seen: map[string]map[string]bool{}}
	for _, lane := range lanes.Items {
		if lane.ArchiveStatus != ArchiveActive {
			continue
		}
		state := LaneState{ID: lane.ID, Status: lane.Text("laneStatus"), Pane: panes[lane.ID], UpdatedAt: lane.UpdatedAt}
		states[lane.ID] = state
		if task, ok := lane.RefField("task"); ok && owns(lane.ID, task.ID) {
			batch.add(task.ID, state)
		}
	}
	for _, rel := range rels {
		if state, exists := states[rel.From.ID]; exists && rel.Kind == RelTrack && owns(rel.From.ID, rel.To.ID) {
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
