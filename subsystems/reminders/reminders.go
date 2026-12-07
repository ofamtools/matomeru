// Package reminders manages persistent reminders linked to the record graph.
package reminders

import (
	"time"

	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/values"
)

// Reminders is the entry point for stored reminders.
type Reminders struct {
	engine *engine
}

// New connects reminders to the record graph and an optional event bus.
func New(reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator, bus *events.Events) *Reminders {
	return &Reminders{engine: newEngine(reader, writer, creator, bus)}
}

// Create stores a pending reminder.
func (r *Reminders) Create(spec ReminderSpec) (Reminder, error) { return r.engine.create(spec) }

// Open reads the reminder named by ref.
func (r *Reminders) Open(ref values.Ref) (Reminder, error) { return r.engine.open(ref) }

// Due returns active reminders whose deadline has arrived and whose snooze
// has expired. A failed read returns nil. A successful read with no due
// reminders returns an empty slice.
func (r *Reminders) Due(now time.Time) []Reminder {
	items, _ := r.QueryDue(now)
	return items
}

// QueryDue returns due reminders or the storage error that prevented reading them.
func (r *Reminders) QueryDue(now time.Time) ([]Reminder, error) { return r.engine.due(now) }

// Pending selects active reminders that are still pending.
func Pending(list []Reminder) []Reminder { return NewView(list).Pending() }

// Overdue selects reminders past their deadline and eligible to fire now.
func Overdue(list []Reminder, now time.Time) []Reminder { return NewView(list).Overdue(now) }

// Snoozed selects reminders still waiting for their wake time.
func Snoozed(list []Reminder, now time.Time) []Reminder { return NewView(list).Snoozed(now) }

// SortByDue returns a copy of the reminders in due order.
func SortByDue(list []Reminder) []Reminder { return NewView(list).SortByDue() }
