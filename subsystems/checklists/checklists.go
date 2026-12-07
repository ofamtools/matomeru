// Package checklists manages living checklists over the shared record graph.
package checklists

import (
	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/values"
)

// Checklists is the entry point for stored checklists.
type Checklists struct {
	engine *engine
}

// New connects checklists to records and an optional event bus.
func New(reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator, bus *events.Events) *Checklists {
	return &Checklists{engine: newEngine(reader, writer, creator, bus)}
}

// Create starts a checklist in the creator's ambient scope.
func (c *Checklists) Create(spec ChecklistSpec) (Checklist, error) {
	return c.engine.create(spec)
}

// Open loads a checklist and its current items.
func (c *Checklists) Open(ref values.Ref) (Checklist, error) {
	return c.engine.open(ref)
}

// Query finds stored checklists using the standard record query.
func (c *Checklists) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return c.engine.query(spec)
}

// Progress counts a checklist's checked and total items.
func Progress(c Checklist) ProgressView { return NewProgress(c) }

// Filter returns the items whose title or notes match query.
func Filter(c Checklist, query string) ChecklistFilter { return NewFilter(c).Search(query) }

// Remaining returns the checklist's unchecked items.
func Remaining(c Checklist) ChecklistItems { return NewFilter(c).OnlyUnchecked().Items() }

// Sort orders a copy of the checklist's items.
func Sort(c Checklist, by string, desc bool) ChecklistItems {
	return NewFilter(c).SortBy(by, desc).Items()
}
