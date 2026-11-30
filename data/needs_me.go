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

// needsMeIndex holds the lookups the collectors share.
type needsMeIndex struct {
	in     NeedsMeInput
	lanes  map[string][]Record // task id -> lanes working on it
	claims map[string]string   // lane id -> claimed pane id
	// reviewed holds the lanes working on a task the owner already reviewed:
	// their "review ready" entry is settled by that review.
	reviewed map[string]bool
	out      []NeedsMeEntry
	seen     map[core.Ref]bool
}

// needsMeSources lists the collectors in the order entries are first added; the
// first source to add a record wins, and the final sort fixes the order.
var needsMeSources = []func(*needsMeIndex){
	(*needsMeIndex).collectTasks,
	(*needsMeIndex).collectQuestions,
	(*needsMeIndex).collectLanes,
	(*needsMeIndex).collectPanes,
}

// NeedsMe returns current owner actions oldest first, breaking timestamp ties
// by record reference. Each source appears once, even if linked more than once.
func NeedsMe(in NeedsMeInput) []NeedsMeEntry {
	idx := newNeedsMeIndex(in)
	for _, collect := range needsMeSources {
		collect(idx)
	}
	slices.SortFunc(idx.out, func(a, b NeedsMeEntry) int {
		if c := a.Since.Compare(b.Since); c != 0 {
			return c
		}
		return strings.Compare(RefText(a.Ref), RefText(b.Ref))
	})
	return idx.out
}

// orderedByRef clones records sorted by reference, so fallback choices are
// deterministic.
func orderedByRef(records []Record) []Record {
	records = slices.Clone(records)
	slices.SortFunc(records, func(a, b Record) int { return strings.Compare(RefText(a.Ref()), RefText(b.Ref())) })
	return records
}

func newNeedsMeIndex(in NeedsMeInput) *needsMeIndex {
	in.Tasks, in.Lanes, in.Panes, in.Questions = orderedByRef(in.Tasks), orderedByRef(in.Lanes), orderedByRef(in.Panes), orderedByRef(in.Questions)
	idx := &needsMeIndex{in: in, lanes: map[string][]Record{}, claims: map[string]string{}, reviewed: map[string]bool{}, seen: map[core.Ref]bool{}}
	tracked := idx.indexRelations()
	ownerReviewed := map[string]bool{}
	for _, task := range in.Tasks {
		ownerReviewed[task.ID] = IsOwnerReviewed(task)
	}
	for _, lane := range in.Lanes {
		if lane.IsArchived() {
			continue
		}
		for task := range laneTaskIDs(lane, tracked[lane.Ref()]) {
			idx.lanes[task] = append(idx.lanes[task], lane)
			idx.reviewed[lane.ID] = idx.reviewed[lane.ID] || ownerReviewed[task]
		}
	}
	return idx
}

// indexRelations fills the claim lookup (first claim wins) and returns, per
// lane, the task ids it tracks.
func (x *needsMeIndex) indexRelations() map[core.Ref]map[string]bool {
	tracked := map[core.Ref]map[string]bool{}
	for _, rel := range x.in.Relations {
		if rel.Kind == RelTrack && IsTaskRef(rel.To) {
			if tracked[rel.From] == nil {
				tracked[rel.From] = map[string]bool{}
			}
			tracked[rel.From][rel.To.ID] = true
		}
		if rel.Kind == RelClaim && IsPaneRef(rel.To) && x.claims[rel.From.ID] == "" {
			x.claims[rel.From.ID] = rel.To.ID
		}
	}
	return tracked
}

// laneTaskIDs is the set of tasks a lane names directly or tracks.
func laneTaskIDs(lane Record, tracked map[string]bool) map[string]bool {
	tasks := map[string]bool{}
	if task, ok := lane.RefField("task"); ok && IsTaskRef(task) {
		tasks[task.ID] = true
	}
	for id := range tracked {
		tasks[id] = true
	}
	return tasks
}

func (x *needsMeIndex) add(rec Record, reason, kind, id string) {
	if rec.IsArchived() || x.seen[rec.Ref()] {
		return
	}
	x.seen[rec.Ref()] = true
	title := rec.Text("title")
	if title == "" {
		title = rec.Text("prompt")
	}
	x.out = append(x.out, NeedsMeEntry{Ref: rec.Ref(), Title: title, Reason: reason, TargetKind: kind, TargetID: id, Since: ideaTime(rec)})
}

// collectTasks adds tasks whose agent needs the owner and done tasks still in
// review that the owner has not reviewed.
func (x *needsMeIndex) collectTasks() {
	for _, task := range x.in.Tasks {
		if task.IsArchived() {
			continue
		}
		if task.Text("agentStatus") == AgentStatusNeedsYou {
			kind, id := x.agentTarget(task)
			x.add(task, "agent needs you", kind, id)
		}
		if task.Text("workStatus") == "done" && !IsOwnerReviewed(task) {
			x.collectDoneUnreviewed(task)
		}
	}
}

// agentTarget picks where to act on a needs-you task: its dispatched pane, else
// a lane (preferring one with a claimed pane), else any pane linked to it.
func (x *needsMeIndex) agentTarget(task Record) (string, string) {
	pane, _ := task.RefField("agentDispatchedPane")
	targetKind, targetID := KindPane, pane.ID
	if targetID == "" {
		for _, lane := range x.lanes[task.ID] {
			targetKind, targetID = KindLane, lane.ID
			if x.claims[lane.ID] != "" {
				break
			}
		}
	}
	if targetID == "" {
		for _, p := range x.in.Panes {
			if linked, _ := p.RefField("task"); linked == task.Ref() && !p.IsArchived() {
				targetID = p.ID
				break
			}
		}
	}
	return targetKind, targetID
}

func (x *needsMeIndex) collectDoneUnreviewed(task Record) {
	for _, lane := range x.lanes[task.ID] {
		if lane.Text("laneStatus") == "review" {
			x.add(task, "finished · not reviewed", KindLane, lane.ID)
			return
		}
	}
}

func (x *needsMeIndex) questionLinked(q Record) bool {
	task, _ := q.RefField("task")
	linked := IsTaskRef(task)
	for _, rel := range x.in.Relations {
		linked = linked || (rel.Kind == RelAbout && ((rel.From == q.Ref() && IsTaskRef(rel.To)) || (rel.To == q.Ref() && IsTaskRef(rel.From))))
	}
	return linked
}

func (x *needsMeIndex) collectQuestions() {
	for _, q := range x.in.Questions {
		if q.Text("status") == "open" && x.questionLinked(q) {
			x.add(q, "open question", KindQuestion, q.ID)
		}
	}
}

func (x *needsMeIndex) collectLanes() {
	for _, lane := range x.in.Lanes {
		status := lane.Text("laneStatus")
		if status == "review" && x.reviewed[lane.ID] {
			continue // work.mark_reviewed on its task settles the lane's review too
		}
		if reason := needsMeLaneReasons[status]; reason != "" {
			x.add(lane, reason, KindLane, lane.ID)
		}
	}
}

func (x *needsMeIndex) collectPanes() {
	for _, pane := range x.in.Panes {
		if slices.Contains([]string{"needs_input", "needs_you"}, pane.Text("runStatus")) {
			x.add(pane, "waiting for input", KindPane, pane.ID)
		}
	}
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
