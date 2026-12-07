package queue

import (
	"strconv"

	"ofam.dev/matomeru/subsystems/values"
)

const (
	statusPending   = "pending"
	statusRunning   = "running"
	statusCompleted = "completed"
	statusFailed    = "failed"
)

// Item is a snapshot of one work record under a queue.
type Item struct {
	record values.Record
}

func newItem(record values.Record) Item { return Item{record: record} }

// Record returns the item's inspectable properties.
func (i Item) Record() values.Record { return i.record }

// Ref identifies this work item.
func (i Item) Ref() values.Ref { return i.record.Ref() }

// Title returns the work label.
func (i Item) Title() string { return i.record.Title() }

// QueueRef identifies the direct containing queue.
func (i Item) QueueRef() values.Ref { return refField(i.record, "parent") }

// TaskRef returns the work's linked task.
func (i Item) TaskRef() values.Ref { return refField(i.record, "task") }

// LaneRef returns the work's linked lane.
func (i Item) LaneRef() values.Ref { return refField(i.record, "lane") }

// Priority returns the primary dispatch rank.
func (i Item) Priority() int { return numberField(i.record.Field("priority")) }

// Order returns the dispatch rank within its priority.
func (i Item) Order() int { return numberField(i.record.Field("order")) }

// Reason returns the recorded failure reason.
func (i Item) Reason() string { return i.record.Field("reason").DisplayText() }

// Status returns the current work state.
func (i Item) Status() string { return i.record.Field("status").DisplayText() }

// IsPending reports whether the item is waiting to be claimed.
func (i Item) IsPending() bool { return i.Status() == statusPending }

// IsRunning reports whether the item has been claimed.
func (i Item) IsRunning() bool { return i.Status() == statusRunning }

// IsCompleted reports whether the item finished successfully.
func (i Item) IsCompleted() bool { return i.Status() == statusCompleted }

// IsFailed reports whether the item stopped with a failure.
func (i Item) IsFailed() bool { return i.Status() == statusFailed }

func refField(rec values.Record, name string) values.Ref {
	ref, _ := rec.Field(name).AsRef()
	return ref
}

func numberField(field values.Field) int {
	switch value := field.Value.(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	}
	n, _ := strconv.Atoi(field.DisplayText())
	return n
}
