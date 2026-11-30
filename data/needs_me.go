package data

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// NeedsMeInput contains only stored records and their links, already scoped by
// the caller. The builder does no I/O and never changes these inputs.
type NeedsMeInput struct {
	Tasks     []Record
	Questions []Record
	Lanes     []Record
	Panes     []Record
	Relations []Relation
}

// NeedsMeEntry is an owner action and the place to perform it. An empty TargetID
// keeps an unlinked needs-you task visible without inventing a navigation target.
type NeedsMeEntry struct {
	Ref        core.Ref  `json:"ref"`
	Title      string    `json:"title"`
	Reason     string    `json:"reason"`
	TargetKind string    `json:"targetKind"`
	TargetID   string    `json:"targetId"`
	Since      time.Time `json:"since"`
}

var needsMeLaneReasons = map[string]string{
	"review": "review ready", "gate_api": "API decision", "pushback": "pushback",
}

// NeedsMe returns current owner actions oldest first, breaking timestamp ties
// by record reference. Each source appears once, even if linked more than once.
func NeedsMe(in NeedsMeInput) []NeedsMeEntry {
	// Stable source order also makes fallback choices deterministic.
	ordered := func(records []Record) []Record {
		records = slices.Clone(records)
		slices.SortFunc(records, func(a, b Record) int { return strings.Compare(RefText(a.Ref()), RefText(b.Ref())) })
		return records
	}
	in.Tasks, in.Lanes, in.Panes, in.Questions = ordered(in.Tasks), ordered(in.Lanes), ordered(in.Panes), ordered(in.Questions)
	var out []NeedsMeEntry
	seen := map[core.Ref]bool{}
	add := func(rec Record, reason, kind, id string) {
		if rec.IsArchived() || seen[rec.Ref()] {
			return
		}
		seen[rec.Ref()] = true
		title := rec.Text("title")
		if title == "" {
			title = rec.Text("prompt")
		}
		out = append(out, NeedsMeEntry{Ref: rec.Ref(), Title: title, Reason: reason, TargetKind: kind, TargetID: id, Since: ideaTime(rec)})
	}
	lanes := map[string][]Record{}
	claims := map[string]string{}
	tracked := map[core.Ref]map[string]bool{}
	for _, rel := range in.Relations {
		if rel.Kind == RelTrack && IsTaskRef(rel.To) {
			if tracked[rel.From] == nil {
				tracked[rel.From] = map[string]bool{}
			}
			tracked[rel.From][rel.To.ID] = true
		}
		if rel.Kind == RelClaim && IsPaneRef(rel.To) && claims[rel.From.ID] == "" {
			claims[rel.From.ID] = rel.To.ID
		}
	}
	for _, lane := range in.Lanes {
		if lane.IsArchived() {
			continue
		}
		tasks := map[string]bool{}
		if task, ok := lane.RefField("task"); ok && IsTaskRef(task) {
			tasks[task.ID] = true
		}
		for id := range tracked[lane.Ref()] {
			tasks[id] = true
		}
		for task := range tasks {
			lanes[task] = append(lanes[task], lane)
		}
	}
	for _, task := range in.Tasks {
		if task.IsArchived() {
			continue
		}
		if task.Text("agentStatus") == AgentStatusNeedsYou {
			pane, _ := task.RefField("agentDispatchedPane")
			targetKind, targetID := KindPane, pane.ID
			if targetID == "" {
				for _, lane := range lanes[task.ID] {
					targetKind, targetID = KindLane, lane.ID
					if claims[lane.ID] != "" {
						break
					}
				}
			}
			if targetID == "" {
				for _, p := range in.Panes {
					if linked, _ := p.RefField("task"); linked == task.Ref() && !p.IsArchived() {
						targetID = p.ID
						break
					}
				}
			}
			add(task, "agent needs you", targetKind, targetID)
		}
		if task.Text("workStatus") == "done" && !IsOwnerReviewed(task) {
			for _, lane := range lanes[task.ID] {
				if lane.Text("laneStatus") == "review" {
					add(task, "finished · not reviewed", KindLane, lane.ID)
					break
				}
			}
		}
	}
	for _, q := range in.Questions {
		task, _ := q.RefField("task")
		linked := IsTaskRef(task)
		for _, rel := range in.Relations {
			linked = linked || (rel.Kind == RelAbout && ((rel.From == q.Ref() && IsTaskRef(rel.To)) || (rel.To == q.Ref() && IsTaskRef(rel.From))))
		}
		if q.Text("status") == "open" && linked {
			add(q, "open question", KindQuestion, q.ID)
		}
	}
	for _, lane := range in.Lanes {
		if reason := needsMeLaneReasons[lane.Text("laneStatus")]; reason != "" {
			add(lane, reason, KindLane, lane.ID)
		}
	}
	for _, pane := range in.Panes {
		if slices.Contains([]string{"needs_input", "needs_you"}, pane.Text("runStatus")) {
			add(pane, "waiting for input", KindPane, pane.ID)
		}
	}
	slices.SortFunc(out, func(a, b NeedsMeEntry) int {
		if c := a.Since.Compare(b.Since); c != 0 {
			return c
		}
		return strings.Compare(RefText(a.Ref), RefText(b.Ref))
	})
	return out
}

// MarkWorkReviewed acknowledges the selected tasks in one undoable change set.
func (s *Store) MarkWorkReviewed(refs []core.Ref, at time.Time, actor core.Actor) (*ChangeSet, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	patches := make([]PatchInput, 0, len(refs))
	seen := map[core.Ref]bool{}
	for _, ref := range refs {
		if !IsTaskRef(ref) {
			return nil, fmt.Errorf("data: %s is not a task", RefText(ref))
		}
		if seen[ref] {
			continue
		}
		seen[ref] = true
		patches = append(patches, PatchInput{Ref: ref, Fields: map[string]any{FieldOwnerReviewedAt: at.UTC().Format(time.RFC3339Nano)}})
	}
	return s.PatchMany(patches, "work.mark_reviewed", "owner reviewed work", actor)
}

// RelationsOfKinds returns every relation whose kind is one of kinds, in one
// query, in the store's usual relation order.
func (s *Store) RelationsOfKinds(kinds ...string) ([]Relation, error) {
	if len(kinds) == 0 {
		return nil, nil
	}
	args := make([]any, len(kinds))
	for i, k := range kinds {
		args[i] = k
	}
	return queryRelations(s.db, "kind IN (?"+strings.Repeat(",?", len(kinds)-1)+")", args...)
}
