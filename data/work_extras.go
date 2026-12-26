package data

import (
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// WorkExtraLane is one lane in a work item's Extras drawer. Children are the
// lanes whose parentLane names it: an agent's breakdown of the item, kept out
// of the owner's outline (D1=B).
type WorkExtraLane struct {
	Ref      core.Ref        `json:"ref"`
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	Status   string          `json:"status"`
	MarkKey  string          `json:"markKey"`
	Branch   string          `json:"branch,omitempty"`
	Worktree string          `json:"worktree,omitempty"`
	PRURL    string          `json:"prUrl,omitempty"`
	Pane     string          `json:"pane,omitempty"`
	Children []WorkExtraLane `json:"children,omitempty"`
}

// WorkExtraSource is one original a work item was refined from.
type WorkExtraSource struct {
	Ref      core.Ref `json:"ref"`
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Lineage  string   `json:"lineage"` // rewrite, split or join
	Archived bool     `json:"archived,omitempty"`
}

// WorkExtras is what a work item's Extras drawer holds besides its notes.
type WorkExtras struct {
	Lanes   []WorkExtraLane   `json:"lanes,omitempty"`
	Sources []WorkExtraSource `json:"sources,omitempty"`
}

// LanesOf returns the top-level lanes working on ref in extras (what
// WorkExtrasFor loaded): lanes work on tasks, so any other record has none.
func LanesOf(extras map[string]WorkExtras, ref core.Ref) []WorkExtraLane {
	if ref.Kind != KindTask {
		return nil
	}
	return extras[ref.ID].Lanes
}

// LaneCount counts the item's lanes, child lanes included.
func (x WorkExtras) LaneCount() int { return countExtraLanes(x.Lanes) }

func countExtraLanes(lanes []WorkExtraLane) int {
	n := len(lanes)
	for _, l := range lanes {
		n += countExtraLanes(l.Children)
	}
	return n
}

// laneStatusMarkKeys maps a laneStatus to the work.mark key (and so glyph and
// tone) a lane row draws with. Unknown statuses fall back to "ready".
var laneStatusMarkKeys = map[string]string{
	"planned":   "queued",
	"running":   "running",
	"review":    "needs-you",
	"gate_api":  "needs-you",
	"pushback":  "needs-you",
	"merged":    "done",
	"done":      "done",
	"parked":    "ready",
	"cancelled": "done",
}

// LaneStatusMarkKey returns the work.mark key for a lane status.
func LaneStatusMarkKey(status string) string {
	if key, ok := laneStatusMarkKeys[strings.ToLower(strings.TrimSpace(status))]; ok {
		return key
	}
	return "ready"
}

// WorkMarkByKey returns the catalog mark with key, or the "ready" mark.
func WorkMarkByKey(key string) WorkMark {
	var fallback WorkMark
	for _, m := range WorkMarkCatalog() {
		if m.Key == key {
			return m
		}
		if m.Key == "ready" {
			fallback = m
		}
	}
	return fallback
}

// lineageKinds names the refiner relation each source arrived by.
var lineageKinds = map[string]string{RelDerivedFrom: TaskTypeRewrite, RelSplitFrom: TaskTypeSplit, RelJoinedFrom: TaskTypeJoin}

// WorkExtrasFor loads every work item's Extras in one batch: all active lanes
// with their claimed panes and track links, and all incoming refiner lineage.
// It runs a fixed number of queries however many items there are.
func WorkExtrasFor(s *Store) (map[string]WorkExtras, error) {
	out := map[string]WorkExtras{}
	if err := addExtraLanes(s, out); err != nil {
		return nil, err
	}
	if err := addExtraSources(s, out); err != nil {
		return nil, err
	}
	return out, nil
}

func addExtraLanes(s *Store, out map[string]WorkExtras) error {
	lanes, err := s.Query(Query{Kind: KindLane})
	if err != nil {
		return err
	}
	rels, err := queryRelations(s.db, "from_kind = ? AND ((kind = ? AND to_kind = ?) OR (kind = ? AND to_kind = ?))",
		KindLane, RelTrack, KindTask, RelClaim, KindPane)
	if err != nil {
		return err
	}
	panes := firstClaimedPanes(rels)
	byID := map[string]Record{}
	children := map[string][]string{}
	var order []string
	// Oldest first, at the top and under each lane: a new lane lands last.
	slices.SortStableFunc(lanes.Items, func(x, y Record) int {
		if c := x.CreatedAt.Compare(y.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	for _, lane := range lanes.Items {
		byID[lane.ID] = lane
		order = append(order, lane.ID)
		if p, ok := lane.RefField("parentLane"); ok && p.ID != "" {
			children[p.ID] = append(children[p.ID], lane.ID)
		}
	}
	tasks, parentOf, err := childMostLaneTasks(s, lanes.Items, rels)
	if err != nil {
		return err
	}
	b := extraLaneBuilder{byID: byID, children: children, panes: panes, tasks: tasks, parentOf: parentOf}
	for _, id := range order {
		for _, taskID := range tasks[id] {
			if b.nestedUnderTaskLane(id, taskID) {
				continue
			}
			x := out[taskID]
			x.Lanes = append(x.Lanes, b.build(id, taskID, map[string]bool{}))
			out[taskID] = x
		}
	}
	return nil
}

// laneTasks maps each lane to the tasks it works on, field first, then track.
func laneTasks(lanes []Record, rels []Relation) map[string][]string {
	tasks := map[string][]string{}
	add := func(laneID, taskID string) {
		for _, t := range tasks[laneID] {
			if t == taskID {
				return
			}
		}
		tasks[laneID] = append(tasks[laneID], taskID)
	}
	for _, lane := range lanes {
		if t, ok := lane.RefField("task"); ok && t.Kind == KindTask && t.ID != "" {
			add(lane.ID, t.ID)
		}
	}
	for _, rel := range rels {
		if rel.Kind == RelTrack {
			add(rel.From.ID, rel.To.ID)
		}
	}
	return tasks
}

type extraLaneBuilder struct {
	byID     map[string]Record
	children map[string][]string
	panes    map[string]string
	tasks    map[string][]string // lane -> its child-most owning tasks
	parentOf map[string]string   // task -> parent task
}

// ownedByDescendant reports whether a task below taskID owns the lane: the
// lane then shows on that task, never on taskID.
func (b extraLaneBuilder) ownedByDescendant(laneID, taskID string) bool {
	return hasDescendantIn(b.parentOf, taskID, b.tasks[laneID])
}

// nestedUnderTaskLane reports whether an ancestor lane of id also works on
// taskID: the lane then draws nested under it, not again at the top. An
// ancestor lane a descendant task owns ends the walk: taskID's tree does not
// descend through it.
func (b extraLaneBuilder) nestedUnderTaskLane(id, taskID string) bool {
	seen := map[string]bool{id: true}
	for cur := id; ; {
		p, ok := b.byID[cur].RefField("parentLane")
		if !ok || p.ID == "" || seen[p.ID] {
			return false
		}
		if _, active := b.byID[p.ID]; !active || b.ownedByDescendant(p.ID, taskID) {
			return false
		}
		if slices.Contains(b.tasks[p.ID], taskID) {
			return true
		}
		seen[p.ID] = true
		cur = p.ID
	}
}

// build draws lane id on taskID with the child lanes under it, leaving out
// those a task below taskID owns.
func (b extraLaneBuilder) build(id, taskID string, seen map[string]bool) WorkExtraLane {
	seen[id] = true
	rec := b.byID[id]
	status := rec.Text(laneStatusField)
	lane := WorkExtraLane{
		Ref: rec.Ref(), ID: id, Title: rec.Text("title"), Status: status, MarkKey: LaneStatusMarkKey(status),
		Branch: rec.Text("branch"), Worktree: rec.Text("worktree"), PRURL: rec.Text("prUrl"), Pane: b.panes[id],
	}
	for _, child := range b.children[id] {
		if !seen[child] && !b.ownedByDescendant(child, taskID) {
			lane.Children = append(lane.Children, b.build(child, taskID, seen))
		}
	}
	return lane
}

func addExtraSources(s *Store, out map[string]WorkExtras) error {
	rels, err := queryRelations(s.db, "from_kind = ? AND to_kind = ? AND kind IN (?, ?, ?)",
		KindTask, KindTask, RelDerivedFrom, RelSplitFrom, RelJoinedFrom)
	if err != nil || len(rels) == 0 {
		return err
	}
	tasks, err := s.Query(Query{Kind: KindTask, IncludeArchived: true})
	if err != nil {
		return err
	}
	byID := make(map[string]Record, len(tasks.Items))
	for _, t := range tasks.Items {
		byID[t.ID] = t
	}
	for _, rel := range rels {
		src, ok := byID[rel.To.ID]
		if !ok {
			continue
		}
		x := out[rel.From.ID]
		x.Sources = append(x.Sources, WorkExtraSource{
			Ref: src.Ref(), ID: src.ID, Title: src.Text("title"), Lineage: lineageKinds[rel.Kind], Archived: src.ArchiveStatus != ArchiveActive,
		})
		out[rel.From.ID] = x
	}
	return nil
}

// WorkExtrasBadgeRules project the collapsed Extras chip from node facts. Notes
// keep their own indicator; these add the lane and source counts beside it.
// Text placeholders {fact} are filled from the node's facts.
func WorkExtrasBadgeRules() []BadgeRule {
	return []BadgeRule{
		{When: "workExtrasInline && !threadExpanded && extraLaneCount > 0", Text: "⎇{extraLaneCount}", Tone: "info"},
		{When: "workExtrasInline && !threadExpanded && extraSourceCount > 0", Text: "⤶{extraSourceCount}", Tone: "muted"},
	}
}
