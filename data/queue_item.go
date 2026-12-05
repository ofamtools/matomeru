package data

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// A queue item is one unit of agent work: a lead task and the tasks that go
// with it. The lead carries the queue state that orders the item
// (queueName, queue, agentStatus); every other task of the item points at
// the lead through the single-valued queueItem ref and carries the same
// queue state, so the Work gutter shows the whole tree queued, sent and
// cleared together. A task belongs to at most one item.
//
// What a submission groups is data: the group arg of a queueing verb, else
// the queue.groupSelection setting.
const (
	// FieldQueueItem is the task ref from a task to the lead of the queue
	// item it goes with. The lead itself has none.
	FieldQueueItem = "queueItem"

	// QueueGroupOne makes every submitted root, with its subtree, one item
	// led by the first root.
	QueueGroupOne = "one"
	// QueueGroupEach makes one item per submitted root, each with its subtree.
	QueueGroupEach = "each"
	// QueueGroupTask makes one item per submitted task with nothing under it
	// (the behaviour before tree items).
	QueueGroupTask = "task"
)

// QueueGroups lists the group values in display order.
var QueueGroups = []string{QueueGroupOne, QueueGroupEach, QueueGroupTask}

// NormalizeQueueGroup returns v when it names a group, else "".
func NormalizeQueueGroup(v string) string {
	v = strings.TrimSpace(v)
	if slices.Contains(QueueGroups, v) {
		return v
	}
	return ""
}

// QueueItemRoots splits submitted roots into the items group makes: one
// list holding them all for QueueGroupOne, else one list per root.
func QueueItemRoots(roots []string, group string) [][]string {
	if len(roots) == 0 {
		return nil
	}
	if group == QueueGroupOne {
		return [][]string{slices.Clone(roots)}
	}
	out := make([][]string, len(roots))
	for i, id := range roots {
		out[i] = []string{id}
	}
	return out
}

// QueueOutlineRow is one task of a queue item, in outline order; Depth 0 is
// a root of the item.
type QueueOutlineRow struct {
	Task  Record `json:"task"`
	Depth int    `json:"depth"`
}

// QueueItemRequest queues one item: Lead with LeadFields patched on it, and
// With (the other roots) going with it. Subtree adds every root's active
// descendants, except ideas and tasks that are already open queue items of
// their own (or go with another item).
type QueueItemRequest struct {
	Lead       string
	LeadFields map[string]any
	With       []string
	Subtree    bool
	Action     string
	Summary    string
}

// QueueItem writes req in one change set (one undo): the lead's fields, the
// queueItem ref and the lead's queue state on every task that goes with it,
// and the release of tasks that went with the lead before but no longer do.
func (s *Store) QueueItem(req QueueItemRequest, actor core.Actor) (*Record, error) {
	lead := strings.TrimSpace(req.Lead)
	if lead == "" {
		return nil, errors.New("data: task ID is required")
	}
	leadRef := core.Ref{Kind: KindTask, ID: lead}
	if err := s.guardAgentFlag(leadRef); err != nil {
		return nil, err
	}
	leadRec, err := s.Get(leadRef)
	if err != nil {
		return nil, err
	}
	tasks, err := s.Query(Query{Kind: KindTask})
	if err != nil {
		return nil, err
	}
	members := queueItemMembers(tasks.Items, lead, req.With, req.Subtree)
	patches := queueItemPatches(tasks.Items, *leadRec, req.LeadFields, members)
	action, summary := cmpOr(req.Action, "queue.item"), cmpOr(req.Summary, fmt.Sprintf("queue task:%s with %d more", lead, len(members)))
	if _, err := s.PatchMany(patches, action, summary, actor); err != nil {
		return nil, err
	}
	return s.Get(leadRef)
}

// queueItemPatches patches the lead with leadFields (and no queueItem of
// its own), every member with the lead's queue state, and releases the
// tasks that went with the lead before and are not members now.
func queueItemPatches(tasks []Record, lead Record, leadFields map[string]any, members []string) []PatchInput {
	fields := make(map[string]any, len(leadFields)+1)
	for k, v := range leadFields {
		fields[k] = v
	}
	fields[FieldQueueItem] = nil
	memberFields := queueItemMemberFields(lead, fields)
	patches := []PatchInput{{Ref: lead.Ref(), Fields: fields}}
	in := map[string]bool{lead.ID: true}
	for _, id := range members {
		in[id] = true
		patches = append(patches, PatchInput{Ref: core.Ref{Kind: KindTask, ID: id}, Fields: memberFields})
	}
	for _, rec := range tasks {
		if ref, ok := rec.RefField(FieldQueueItem); ok && ref.ID == lead.ID && !in[rec.ID] {
			patches = append(patches, PatchInput{Ref: rec.Ref(), Fields: queueItemReleaseFields()})
		}
	}
	return patches
}

// queueItemMemberFields is the queue state every other task of an item
// copies from its lead (after the lead's patch).
func queueItemMemberFields(lead Record, patch map[string]any) map[string]any {
	value := func(name string) any {
		if v, ok := patch[name]; ok {
			return v
		}
		v, _ := lead.Value(name)
		return v
	}
	return map[string]any{
		FieldQueueItem:        lead.Ref(),
		FieldQueueName:        value(FieldQueueName),
		FieldQueue:            value(FieldQueue),
		"forAgent":            true,
		"agentStatus":         AgentStatusQueued,
		"agentDispatchedAt":   nil,
		"agentDispatchedPane": nil,
	}
}

// queueItemReleaseFields clears a task's queue state when it leaves an item.
func queueItemReleaseFields() map[string]any {
	return map[string]any{
		FieldQueueItem:        nil,
		"forAgent":            false,
		"agentStatus":         AgentStatusNone,
		"agentDispatchedAt":   nil,
		"agentDispatchedPane": nil,
	}
}

// queueItemMembers lists the tasks that go with lead, in pre-order: each
// root of with, and with subtree every root's descendants (the lead's too),
// plus the tasks that went with any of the roots as leads before.
func queueItemMembers(tasks []Record, lead string, with []string, subtree bool) []string {
	w := newQueueItemWalk(tasks, lead, with)
	for _, id := range append([]string{lead}, with...) {
		w.root(strings.TrimSpace(id), subtree)
	}
	for _, rec := range tasks {
		if ref, ok := rec.RefField(FieldQueueItem); ok && w.roots[ref.ID] {
			w.add(rec.ID)
		}
	}
	return slices.DeleteFunc(w.out, func(id string) bool { return id == lead })
}

// queueItemWalk collects an item's tasks over the task tree.
type queueItemWalk struct {
	roots    map[string]bool
	byID     map[string]Record
	children map[string][]Record
	seen     map[string]bool
	out      []string
}

func newQueueItemWalk(tasks []Record, lead string, with []string) *queueItemWalk {
	w := &queueItemWalk{
		roots: map[string]bool{lead: true}, byID: make(map[string]Record, len(tasks)),
		children: map[string][]Record{}, seen: map[string]bool{lead: true},
	}
	for _, id := range with {
		w.roots[strings.TrimSpace(id)] = true
	}
	for _, rec := range tasks {
		w.byID[rec.ID] = rec
		if parent, ok := rec.RefField("parent"); ok && parent.Kind == KindTask && parent.ID != "" {
			w.children[parent.ID] = append(w.children[parent.ID], rec)
		}
	}
	for id := range w.children {
		sortTreeSiblings(w.children[id], "order")
	}
	return w
}

func (w *queueItemWalk) add(id string) {
	if !w.seen[id] {
		w.seen[id] = true
		w.out = append(w.out, id)
	}
}

// root adds a known, non-idea root and, with subtree, its descendants.
func (w *queueItemWalk) root(id string, subtree bool) {
	rec, known := w.byID[id]
	if !known || IsIdea(rec) {
		return
	}
	w.add(id)
	if subtree {
		w.descend(id)
	}
}

// descend adds id's descendants, leaving out ideas and tasks of other
// items (with everything under them).
func (w *queueItemWalk) descend(id string) {
	for _, child := range w.children[id] {
		if w.seen[child.ID] || IsIdea(child) || inOtherQueueItem(child, w.roots) {
			continue
		}
		w.add(child.ID)
		w.descend(child.ID)
	}
}

// inOtherQueueItem reports whether rec is an open queue item of its own or
// goes with an item led outside roots, so a subtree walk leaves it alone.
func inOtherQueueItem(rec Record, roots map[string]bool) bool {
	if roots[rec.ID] {
		return false
	}
	if ref, ok := rec.RefField(FieldQueueItem); ok && ref.ID != "" {
		return !roots[ref.ID]
	}
	return isAgentFlaggedTask(rec) && matchesAgentQueueStatus(effectiveAgentStatus(rec), "open")
}

// queueItemLead returns the lead rec goes with when that lead is a live
// item (an active, agent-flagged task that goes with no other item).
func queueItemLead(rec Record, byID map[string]Record) (string, bool) {
	ref, ok := rec.RefField(FieldQueueItem)
	if !ok || ref.ID == "" || ref.ID == rec.ID {
		return "", false
	}
	lead, known := byID[ref.ID]
	if !known || lead.IsArchived() || !isAgentFlaggedTask(lead) {
		return "", false
	}
	if up, ok := lead.RefField(FieldQueueItem); ok && up.ID != "" {
		return "", false
	}
	return lead.ID, true
}

// queueItemMembersByLead indexes the active tasks that go with each live
// lead.
func queueItemMembersByLead(tasks []Record, byID map[string]Record) map[string][]Record {
	out := map[string][]Record{}
	for _, rec := range tasks {
		if rec.IsArchived() {
			continue
		}
		if lead, ok := queueItemLead(rec, byID); ok {
			out[lead] = append(out[lead], rec)
		}
	}
	return out
}

// queueItemOutline arranges lead and the tasks that go with it as an
// outline: the lead's tree first, then the other roots' trees.
func queueItemOutline(lead Record, members []Record) []QueueOutlineRow {
	if len(members) == 0 {
		return nil
	}
	nodes := BuildTree(append([]Record{lead}, members...), "parent", "order", false)
	if i := slices.IndexFunc(nodes, func(n TreeNode) bool { return n.Record.ID == lead.ID }); i > 0 {
		node := nodes[i]
		nodes = append([]TreeNode{node}, slices.Delete(nodes, i, i+1)...)
	}
	var out []QueueOutlineRow
	var flatten func(list []TreeNode, depth int)
	flatten = func(list []TreeNode, depth int) {
		for _, n := range list {
			out = append(out, QueueOutlineRow{Task: n.Record, Depth: depth})
			flatten(n.Children, depth+1)
		}
	}
	flatten(nodes, 0)
	return out
}

// TaskIDs is every task the item carries: its lead, then the outline.
func (it AgentQueueItem) TaskIDs() []string {
	ids := []string{it.Task.ID}
	for _, row := range it.Outline {
		if row.Task.ID != it.Task.ID {
			ids = append(ids, row.Task.ID)
		}
	}
	return ids
}

// Extra is how many tasks the item carries besides its lead (the "+N").
func (it AgentQueueItem) Extra() int {
	return len(it.TaskIDs()) - 1
}

// expandQueueItems adds to ids every task that goes with a lead among them,
// so stamping a dispatched item stamps its whole tree.
func (s *Store) expandQueueItems(ids []string) ([]string, error) {
	tasks, err := s.Query(Query{Kind: KindTask})
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Record, len(tasks.Items))
	for _, rec := range tasks.Items {
		byID[rec.ID] = rec
	}
	members := queueItemMembersByLead(tasks.Items, byID)
	out := slices.Clone(ids)
	for _, id := range ids {
		for _, m := range members[strings.TrimSpace(id)] {
			out = append(out, m.ID)
		}
	}
	return out, nil
}

// queueItemReleasePatches clears the queue state of every task that goes
// with lead.
func (s *Store) queueItemReleasePatches(lead string) ([]PatchInput, error) {
	tasks, err := s.Query(Query{Kind: KindTask, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	var out []PatchInput
	for _, rec := range tasks.Items {
		if ref, ok := rec.RefField(FieldQueueItem); ok && ref.ID == lead && rec.ID != lead {
			out = append(out, PatchInput{Ref: rec.Ref(), Fields: queueItemReleaseFields()})
		}
	}
	return out, nil
}
