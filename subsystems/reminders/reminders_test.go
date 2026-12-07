package reminders_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/reminders"
	"ofam.dev/matomeru/subsystems/values"
)

func openRecords(t *testing.T, path string, schema data.Schema) *records.Records {
	t.Helper()
	store, err := records.OpenStore(path)
	check(t, err)
	t.Cleanup(func() { check(t, store.Close()) })
	store.Registry().Register(schema)
	return records.New(store)
}

func reminderSchema(t *testing.T) data.Schema {
	t.Helper()
	cfg, err := config.New("")
	check(t, err)
	noun, err := cfg.Load(values.Ref{Kind: "noun", ID: "reminder"})
	check(t, err)
	encoded, err := json.Marshal(noun.Raw())
	check(t, err)
	var schema data.Schema
	check(t, json.Unmarshal(encoded, &schema))
	if problems := data.ValidateSchema(schema); len(problems) != 0 {
		t.Fatalf("invalid configured reminder schema: %v", problems)
	}
	page, ok, err := cfg.Pages().PageConfig("reminders")
	check(t, err)
	if !ok || !page.CanOpenStandalone() || len(page.Regions) != 2 ||
		page.Regions[0].Source.Kind != "reminder" || page.Regions[1].Follows != page.Regions[0].ID {
		t.Fatalf("reminders page config = %+v, found = %v", page, ok)
	}
	return data.NormalizeSchema(schema)
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func requireRefs(t *testing.T, items []reminders.Reminder, want ...values.Ref) {
	t.Helper()
	got := make([]values.Ref, 0, len(items))
	for _, item := range items {
		got = append(got, item.Ref())
	}
	if !slices.Equal(got, want) {
		t.Fatalf("reminder refs = %v, want %v", got, want)
	}
}

func requireRelated(t *testing.T, reader values.GraphReader, from values.Ref, hop string, want values.Ref) {
	t.Helper()
	got, err := reader.Related(from, hop)
	check(t, err)
	if !slices.ContainsFunc(got, func(rec values.Record) bool { return rec.Ref() == want }) {
		t.Fatalf("%s related via %s = %v, missing %s", from, hop, got, want)
	}
}

func TestReminderLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reminders.db")
	schema := reminderSchema(t)
	r := openRecords(t, path, schema)
	reader := r.Reader()
	bus := events.New()
	set := reminders.New(reader, r.Writer(), r.Creator(), bus)

	target, err := r.Create("task", values.Map{"title": "Release"})
	check(t, err)
	deadline := time.Date(2026, 12, 7, 10, 0, 0, 235, time.UTC)
	wake := deadline.Add(time.Hour)
	item, err := set.Create(reminders.ReminderSpec{
		Title: "Check release", Message: "Verify published artifacts", DueAt: deadline,
		Priority: 3, Recurring: true, TargetRef: target.Ref(),
	})
	check(t, err)
	if item.Title() != "Check release" || item.Message() != "Verify published artifacts" ||
		!item.DueAt().Equal(deadline) || item.Priority() != 3 || !item.Recurring() ||
		item.TargetRef() != target.Ref() || !item.IsPending() || item.IsAcked() {
		t.Fatalf("wrong initial reminder: %s", item.Ref())
	}
	requireRelated(t, reader, item.Ref(), "targetRef", target.Ref())
	requireRelated(t, reader, target.Ref(), "reminder", item.Ref())
	if due := set.Due(deadline.Add(-time.Nanosecond)); due == nil || len(due) != 0 {
		t.Fatalf("due before deadline = %v, want empty non-nil slice", due)
	}
	requireRefs(t, set.Due(deadline), item.Ref())
	requireRefs(t, reminders.Overdue([]reminders.Reminder{item}, deadline))
	requireRefs(t, reminders.Overdue([]reminders.Reminder{item}, deadline.Add(time.Nanosecond)), item.Ref())

	snoozed, err := item.Snooze(wake)
	check(t, err)
	beforeWake := wake.Add(-time.Nanosecond)
	browse := []reminders.Reminder{snoozed}
	requireRefs(t, reminders.Pending(browse), item.Ref())
	requireRefs(t, reminders.Snoozed(browse, beforeWake), item.Ref())
	requireRefs(t, reminders.Overdue(browse, beforeWake))
	requireRefs(t, set.Due(beforeWake))
	requireRefs(t, reminders.Snoozed(browse, wake))
	requireRefs(t, reminders.Overdue(browse, wake), item.Ref())
	requireRefs(t, set.Due(wake), item.Ref())

	// The status event arrives after the underlying write and outside the
	// mutation lock. The subscriber can repeat the acknowledgment safely.
	id := bus.Subscribe("reminder.acked", func(ev events.Event) {
		current, err := set.Open(ev.Subject)
		check(t, err)
		if !current.IsAcked() || !current.SnoozedUntil().IsZero() {
			t.Fatal("subscriber observed an unacknowledged or still snoozed record")
		}
		_, err = current.Ack()
		check(t, err)
	})
	acked, err := item.Ack()
	check(t, err)
	bus.Unsubscribe(id)
	if acked.IsPending() || acked.IsDue(wake) || !acked.IsAcked() {
		t.Fatal("acknowledged reminder is still eligible")
	}
	requireRefs(t, set.Due(wake))

	nextDue := wake.Add(time.Hour)
	next, err := item.FollowUp("Verify the mirror", nextDue)
	check(t, err)
	if next.Ref() == item.Ref() || next.FollowUpOf() != item.Ref() ||
		next.TargetRef() != target.Ref() || !next.IsPending() || next.Message() != "Verify the mirror" ||
		next.Title() != item.Title() || !next.DueAt().Equal(nextDue) || !next.Recurring() || next.Priority() != item.Priority() {
		t.Fatalf("incorrect follow-up: %s", next.Ref())
	}
	requireRelated(t, reader, next.Ref(), "followUpOf", item.Ref())
	requireRelated(t, reader, item.Ref(), "reminder", next.Ref())
	requireRefs(t, set.Due(nextDue), next.Ref())

	dismissed, err := next.Dismiss()
	check(t, err)
	if dismissed.IsPending() || dismissed.IsAcked() || dismissed.IsDue(nextDue) {
		t.Fatal("dismissed reminder is still eligible")
	}
	reopened := openRecords(t, path, schema)
	persisted := reminders.New(reopened.Reader(), reopened.Writer(), reopened.Creator(), nil)
	if after, err := persisted.Open(next.Ref()); err != nil || after.Status() != dismissed.Status() || after.FollowUpOf() != item.Ref() {
		t.Fatalf("stored dismissed follow-up = %s, %s, %v", after.Status(), after.FollowUpOf(), err)
	}
	requireRefs(t, persisted.Due(nextDue))

	history := bus.History()
	var topics []string
	for _, event := range history {
		topics = append(topics, event.Topic)
	}
	wantTopics := []string{"reminder.created", "reminder.snoozed", "reminder.acked", "reminder.followed_up", "reminder.dismissed"}
	if !slices.Equal(topics, wantTopics) {
		t.Fatalf("lifecycle topics = %v, want %v", topics, wantTopics)
	}
	follow := history[3]
	if follow.Subject != next.Ref() || follow.Payload["followUpOf"] != item.Ref() || follow.Payload["targetRef"] != target.Ref() {
		t.Fatalf("follow-up event references = %+v", follow)
	}
}

func TestReminderDueOrderAndNamedInstance(t *testing.T) {
	r := openRecords(t, filepath.Join(t.TempDir(), "reminders.db"), reminderSchema(t))
	set := reminders.New(r.Reader(), r.Writer(), r.Creator(), nil)
	reminders.Register(reminders.DefaultKey, set)
	t.Cleanup(func() { reminders.Remove(reminders.DefaultKey) })
	if got, ok := reminders.Get(reminders.DefaultKey); !ok || got != set || !slices.Equal(reminders.Keys(), []string{reminders.DefaultKey}) {
		t.Fatalf("named instance registration did not round trip")
	}

	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	undated, err := reminders.Create(reminders.ReminderSpec{Title: "Undated"})
	check(t, err)
	low, err := reminders.Create(reminders.ReminderSpec{Title: "Routine", DueAt: now, Priority: 1})
	check(t, err)
	high, err := reminders.Create(reminders.ReminderSpec{Title: "Urgent", DueAt: now, Priority: 3})
	check(t, err)
	input := []reminders.Reminder{undated, low, high}
	requireRefs(t, reminders.SortByDue(input), high.Ref(), low.Ref(), undated.Ref())
	requireRefs(t, input, undated.Ref(), low.Ref(), high.Ref())
	loaded, err := reminders.Open(high.Ref())
	check(t, err)
	if loaded.Ref() != high.Ref() {
		t.Fatal("opening through the default instance returned the wrong record")
	}
	due, err := reminders.QueryDue(now)
	check(t, err)
	requireRefs(t, due, high.Ref(), low.Ref())
	requireRefs(t, reminders.Due(now), high.Ref(), low.Ref())

	reminders.Remove(reminders.DefaultKey)
	if due := reminders.Due(now); due != nil {
		t.Fatalf("missing instance returned due reminders: %v", due)
	}
	if _, err := reminders.QueryDue(now); err == nil {
		t.Fatal("missing default instance did not report an error")
	}
}
