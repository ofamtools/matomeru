package data

import "slices"

// A lane linked to several tasks of one branch belongs to the child-most of
// them: a parent task never shows a lane one of its descendants also owns.
// Tasks on separate branches each keep the lane.

// loadTaskParents maps every task to its parent task, archived ones included.
func loadTaskParents(s *Store) (map[string]string, error) {
	tasks, err := s.Query(Query{Kind: KindTask, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	parentOf := make(map[string]string, len(tasks.Items))
	for _, task := range tasks.Items {
		if parent, ok := task.RefField("parent"); ok && parent.Kind == KindTask && parent.ID != "" && parent.ID != task.ID {
			parentOf[task.ID] = parent.ID
		}
	}
	return parentOf, nil
}

// reachesAncestor reports whether walking up parentOf from desc meets anc. A
// parent cycle ends the walk.
func reachesAncestor(parentOf map[string]string, desc, anc string) bool {
	seen := map[string]bool{desc: true}
	for cur := parentOf[desc]; cur != "" && !seen[cur]; cur = parentOf[cur] {
		if cur == anc {
			return true
		}
		seen[cur] = true
	}
	return false
}

// isStrictAncestor reports whether anc is above desc and desc is not above
// anc: two tasks in a parent cycle are not each other's strict ancestor.
func isStrictAncestor(parentOf map[string]string, anc, desc string) bool {
	if anc == "" || desc == "" || anc == desc {
		return false
	}
	return reachesAncestor(parentOf, desc, anc) && !reachesAncestor(parentOf, anc, desc)
}

// hasDescendantIn reports whether one of taskIDs is strictly below taskID.
func hasDescendantIn(parentOf map[string]string, taskID string, taskIDs []string) bool {
	return slices.ContainsFunc(taskIDs, func(other string) bool {
		return isStrictAncestor(parentOf, taskID, other)
	})
}

// childMostTaskOwners keeps, in order, the tasks of taskIDs that have no
// strict descendant in taskIDs.
func childMostTaskOwners(taskIDs []string, parentOf map[string]string) []string {
	var out []string
	for _, candidate := range taskIDs {
		if !hasDescendantIn(parentOf, candidate, taskIDs) {
			out = append(out, candidate)
		}
	}
	return out
}

// childMostLaneTasks maps each lane to its child-most owning tasks, field
// link first, then track links. It also returns the task parent map.
func childMostLaneTasks(s *Store, lanes []Record, rels []Relation) (map[string][]string, map[string]string, error) {
	parentOf, err := loadTaskParents(s)
	if err != nil {
		return nil, nil, err
	}
	tasks := laneTasks(lanes, rels)
	for id, tids := range tasks {
		tasks[id] = childMostTaskOwners(tids, parentOf)
	}
	return tasks, parentOf, nil
}
