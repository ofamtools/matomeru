// Package queue manages persistent agent work queues over the record graph.
package queue

import (
	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/values"
)

// Queue is the entry point for named queues and their work.
type Queue struct {
	engine *engine
}

// New connects a queue instance to the shared record APIs and event bus.
func New(reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator, bus *events.Events) *Queue {
	return &Queue{engine: newEngine(reader, writer, creator, bus)}
}

// Create stores a named work queue.
func (q *Queue) Create(spec QueueSpec) (WorkQueue, error) { return q.engine.create(spec) }

// Open loads a queue and the current snapshot of its direct work.
func (q *Queue) Open(ref values.Ref) (WorkQueue, error) { return q.engine.open(ref) }

// Enqueue attaches one pending item to the queue identified by ref.
func (q *Queue) Enqueue(ref values.Ref, spec ItemSpec) (Item, error) {
	return q.engine.enqueue(ref, spec)
}

// Pending returns the pending items in dispatch order.
func Pending(q WorkQueue) []Item { return NewView(q).Pending() }

// Running returns the running items in dispatch order.
func Running(q WorkQueue) []Item { return NewView(q).Running() }

// Filter returns the items whose record properties match text.
func Filter(q WorkQueue, text string) []Item { return NewView(q).Filter(text) }

// SortBy sorts a copy of the queue's items by property.
func SortBy(q WorkQueue, field string, desc bool) []Item { return NewView(q).SortBy(field, desc) }
