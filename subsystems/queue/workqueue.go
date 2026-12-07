package queue

import (
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

// WorkQueue is a snapshot of a stored queue and its direct items. Its
// mutation methods act on the current records and return fresh values.
type WorkQueue struct {
	record values.Record
	items  []Item
	engine *engine
}

func newWorkQueue(record values.Record, items []Item, e *engine) WorkQueue {
	return WorkQueue{record: record, items: items, engine: e}
}

func (q WorkQueue) withRecord(rec values.Record) WorkQueue {
	q.record = rec
	return q
}

// Ref identifies this queue.
func (q WorkQueue) Ref() values.Ref { return q.record.Ref() }

// Title returns the queue name.
func (q WorkQueue) Title() string { return q.record.Title() }

// Record returns the queue's inspectable properties.
func (q WorkQueue) Record() values.Record { return q.record }

// ProjectRef returns the linked project.
func (q WorkQueue) ProjectRef() values.Ref { return refField(q.record, "project") }

// LaneRef returns the linked lane.
func (q WorkQueue) LaneRef() values.Ref { return refField(q.record, "lane") }

// Harness returns the queue's default agent harness.
func (q WorkQueue) Harness() string { return q.record.Field("defaultHarness").DisplayText() }

// Model returns the queue's agent model.
func (q WorkQueue) Model() string { return q.record.Field("model").DisplayText() }

// PromptTemplate returns the queue's configured agent prompt.
func (q WorkQueue) PromptTemplate() string { return q.record.Field("promptOverride").DisplayText() }

// MaxConcurrent returns the running item cap. Nonpositive values leave it uncapped.
func (q WorkQueue) MaxConcurrent() int { return numberField(q.record.Field("maxConcurrent")) }

// IsPaused reports whether the snapshot has paused dispatch.
func (q WorkQueue) IsPaused() bool {
	paused, _ := q.record.Field("paused").AsBool()
	return paused
}

// Items returns a copy of the direct work snapshot in dispatch order.
func (q WorkQueue) Items() []Item { return slices.Clone(q.items) }

// View returns a pure decorator over the current snapshot.
func (q WorkQueue) View() QueueView { return NewView(q) }

// Pause stops future claims while leaving running work in place.
func (q WorkQueue) Pause() (WorkQueue, error) { return q.engine.setPaused(q.Ref(), true) }

// Resume makes pending items eligible again.
func (q WorkQueue) Resume() (WorkQueue, error) { return q.engine.setPaused(q.Ref(), false) }

// EditAgent edits the queue's default harness and prompt together.
func (q WorkQueue) EditAgent(harness, prompt string) (WorkQueue, error) {
	return q.engine.editAgent(q.Ref(), harness, prompt)
}

// Reorder changes one item's order within its priority.
func (q WorkQueue) Reorder(itemRef values.Ref, order int) (Item, error) {
	return q.engine.reorder(q.Ref(), itemRef, order)
}

// ClaimNext marks one eligible item running. It returns false when the
// queue is paused, full, or empty.
func (q WorkQueue) ClaimNext() (Item, bool, error) { return q.engine.claimNext(q.Ref()) }

// Complete marks a running item completed.
func (q WorkQueue) Complete(itemRef values.Ref) (Item, error) {
	return q.engine.finish(q.Ref(), itemRef, statusCompleted, "")
}

// Fail marks a running item failed and records the reason.
func (q WorkQueue) Fail(itemRef values.Ref, reason string) (Item, error) {
	return q.engine.finish(q.Ref(), itemRef, statusFailed, reason)
}
