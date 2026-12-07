package reminders

import (
	"fmt"
	"sync"
	"time"

	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/values"
)

const (
	reminderKind = "reminder"

	statusPending   = "pending"
	statusAcked     = "acked"
	statusDismissed = "dismissed"

	topicCreated    = "reminder.created"
	topicSnoozed    = "reminder.snoozed"
	topicAcked      = "reminder.acked"
	topicDismissed  = "reminder.dismissed"
	topicFollowedUp = "reminder.followed_up"
)

type engine struct {
	mu      sync.Mutex
	reader  values.GraphReader
	writer  values.RecordWriter
	creator values.RecordCreator
	bus     *events.Events
}

func newEngine(reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator, bus *events.Events) *engine {
	return &engine{reader: reader, writer: writer, creator: creator, bus: bus}
}

func (e *engine) create(spec ReminderSpec) (Reminder, error) {
	return e.mutate(topicCreated, func() (Reminder, bool, error) {
		reminder, err := e.insert(spec, values.Ref{})
		return reminder, err == nil, err
	})
}

func (e *engine) insert(spec ReminderSpec, source values.Ref) (Reminder, error) {
	rec, err := e.creator.Create(reminderKind, spec.fields(source))
	if err != nil {
		return Reminder{}, err
	}
	return newReminder(rec, e), nil
}

func (e *engine) open(ref values.Ref) (Reminder, error) {
	if ref.Kind != reminderKind || ref.ID == "" {
		return Reminder{}, fmt.Errorf("reminders: expected a reminder reference, got %s", ref)
	}
	rec, err := e.reader.Load(ref)
	if err != nil {
		return Reminder{}, err
	}
	return newReminder(rec, e), nil
}

func (e *engine) due(now time.Time) ([]Reminder, error) {
	set, err := e.reader.Query(values.QuerySpec{Kind: reminderKind})
	if err != nil {
		return nil, err
	}
	recs := set.Items()
	items := make([]Reminder, 0, len(recs))
	for _, rec := range recs {
		items = append(items, newReminder(rec, e))
	}
	return NewView(items).due(now), nil
}

func (e *engine) transition(ref values.Ref, status string, until time.Time, topic string) (Reminder, error) {
	return e.mutate(topic, func() (Reminder, bool, error) {
		current, err := e.open(ref)
		if err != nil {
			return Reminder{}, false, err
		}
		if current.Status() == status && current.SnoozedUntil().Equal(until) {
			return current, false, nil
		}
		saved, err := e.writer.Patch(ref, values.Map{"status": status, "snoozedUntil": timeText(until)})
		if err != nil {
			return Reminder{}, false, err
		}
		return newReminder(saved.Record(), e), true, nil
	})
}

func (e *engine) followUp(ref values.Ref, note string, nextDue time.Time) (Reminder, error) {
	return e.mutate(topicFollowedUp, func() (Reminder, bool, error) {
		source, err := e.open(ref)
		if err != nil {
			return Reminder{}, false, err
		}
		child, err := e.insert(source.followUpSpec(note, nextDue), source.Ref())
		return child, err == nil, err
	})
}

func (e *engine) mutate(topic string, write func() (Reminder, bool, error)) (Reminder, error) {
	e.mu.Lock()
	reminder, changed, err := write()
	e.mu.Unlock()
	if err == nil && changed && e.bus != nil {
		e.bus.Emit(reminder.event(topic))
	}
	return reminder, err
}
