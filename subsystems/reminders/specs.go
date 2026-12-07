package reminders

import (
	"time"

	"ofam.dev/matomeru/subsystems/values"
)

// ReminderSpec describes a reminder to store. Recurring records intent;
// scheduling callers supply the cadence. A zero DueAt leaves it undated.
type ReminderSpec struct {
	Title     string     `json:"title"`
	Message   string     `json:"message,omitempty"`
	DueAt     time.Time  `json:"dueAt,omitempty"`
	Priority  int        `json:"priority,omitempty"`
	Recurring bool       `json:"recurring,omitempty"`
	TargetRef values.Ref `json:"targetRef,omitempty"`
}

func (s ReminderSpec) fields(source values.Ref) values.Map {
	fields := values.Map{
		"title": s.Title, "message": s.Message, "dueAt": timeText(s.DueAt),
		"priority": s.Priority, "recurring": s.Recurring, "status": statusPending,
	}
	if !s.TargetRef.IsZero() {
		fields["targetRef"] = s.TargetRef
	}
	if !source.IsZero() {
		fields["followUpOf"] = source
	}
	return fields
}
