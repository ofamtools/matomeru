package reminders

import (
	"strconv"
	"time"

	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/values"
)

// Reminder is a persisted reminder snapshot. Mutations operate on its
// current stored identity and return the resulting snapshot.
type Reminder struct {
	record values.Record
	engine *engine
}

func newReminder(rec values.Record, engine *engine) Reminder {
	return Reminder{record: rec, engine: engine}
}

// Ref returns the reminder record reference.
func (r Reminder) Ref() values.Ref { return r.record.Ref() }

// Title returns the reminder title.
func (r Reminder) Title() string { return r.record.Title() }

// Message returns the alert text.
func (r Reminder) Message() string { return r.record.Field("message").DisplayText() }

// DueAt returns the original deadline, or zero when undated.
func (r Reminder) DueAt() time.Time { return fieldTime(r.record.Field("dueAt")) }

// Priority returns the reminder priority.
func (r Reminder) Priority() int {
	priority, _ := strconv.Atoi(r.record.Field("priority").DisplayText())
	return priority
}

// Recurring reports the stored recurrence flag.
func (r Reminder) Recurring() bool {
	recurring, _ := r.record.Field("recurring").AsBool()
	return recurring
}

// TargetRef returns the attached record's reference, if present.
func (r Reminder) TargetRef() values.Ref {
	target, _ := r.record.Field("targetRef").AsRef()
	return target
}

// FollowUpOf is the preceding reminder's reference, if present.
func (r Reminder) FollowUpOf() values.Ref {
	source, _ := r.record.Field("followUpOf").AsRef()
	return source
}

// Status returns the reminder's lifecycle status.
func (r Reminder) Status() string {
	if status := r.record.Field("status").DisplayText(); status != "" {
		return status
	}
	return statusPending
}

// SnoozedUntil returns the stored wake time, if present.
func (r Reminder) SnoozedUntil() time.Time { return fieldTime(r.record.Field("snoozedUntil")) }

// IsPending reports whether the active reminder still awaits acknowledgment or dismissal.
func (r Reminder) IsPending() bool {
	return !r.Ref().IsZero() && r.Status() == statusPending && r.record.Field("archiveStatus").DisplayText() != "archived"
}

// IsDue reports whether the deadline has arrived and no snooze is active.
func (r Reminder) IsDue(now time.Time) bool {
	due := r.DueAt()
	return r.IsPending() && !due.IsZero() && !now.Before(due) && !r.IsSnoozed(now)
}

// IsSnoozed reports whether now is strictly before the pending reminder's wake time.
func (r Reminder) IsSnoozed(now time.Time) bool {
	until := r.SnoozedUntil()
	return r.IsPending() && !until.IsZero() && now.Before(until)
}

// IsAcked reports whether the reminder has been acknowledged.
func (r Reminder) IsAcked() bool { return r.Status() == statusAcked }

// Ack acknowledges the reminder and clears its snooze.
func (r Reminder) Ack() (Reminder, error) {
	return r.engine.transition(r.Ref(), statusAcked, time.Time{}, topicAcked)
}

// Snooze returns the reminder to pending and defers its eligibility to the wake time.
func (r Reminder) Snooze(until time.Time) (Reminder, error) {
	return r.engine.transition(r.Ref(), statusPending, until, topicSnoozed)
}

// Dismiss dismisses the reminder and clears its snooze.
func (r Reminder) Dismiss() (Reminder, error) {
	return r.engine.transition(r.Ref(), statusDismissed, time.Time{}, topicDismissed)
}

// FollowUp creates a linked pending reminder whose message is note.
func (r Reminder) FollowUp(note string, nextDue time.Time) (Reminder, error) {
	return r.engine.followUp(r.Ref(), note, nextDue)
}

func (r Reminder) followUpSpec(note string, nextDue time.Time) ReminderSpec {
	return ReminderSpec{
		Title: r.Title(), Message: note, DueAt: nextDue,
		Priority: r.Priority(), Recurring: r.Recurring(), TargetRef: r.TargetRef(),
	}
}

func (r Reminder) event(topic string) events.Event {
	return events.Event{
		Topic: topic, Subject: r.Ref(), At: time.Now().UTC(),
		Payload: values.Map{"targetRef": r.TargetRef(), "followUpOf": r.FollowUpOf()},
	}
}

func fieldTime(f values.Field) time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, f.DisplayText())
	return parsed
}

func timeText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
