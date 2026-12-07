package messaging_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems/messaging"
	"ofam.dev/matomeru/subsystems/values"
)

// memStore is an in-memory record store behind the values handles the
// messaging subsystem takes: reader, creator and the writer its records
// carry. (The same calls run over real SQLite in subsystems/peers_test.go.)
type memStore struct {
	schema values.Schema
	order  []string
	rows   map[string]values.Map
	rev    int64
}

func newMemStore(kinds ...string) *memStore {
	choices := make([]values.ChoiceOption, len(kinds))
	for i, k := range kinds {
		choices[i] = values.ChoiceOption{Value: k, Label: k}
	}
	return &memStore{
		rows: map[string]values.Map{},
		schema: values.Schema{Kind: messaging.Kind, Plural: "Messages", SummaryField: "subject", Fields: []values.Field{
			{Name: "msgKind", Kind: values.FieldChoice, Choices: choices},
		}},
	}
}

func (s *memStore) record(id string) values.Record {
	return values.NewRecord(values.Ref{Kind: messaging.Kind, ID: id}, s.schema, s.rows[id], s, s)
}

func (s *memStore) Create(kind string, fields values.Map) (values.Record, error) {
	if kind != messaging.Kind {
		return values.Record{}, fmt.Errorf("mem: no kind %q", kind)
	}
	s.rev++
	id := fmt.Sprintf("m%d", s.rev)
	row := values.Map{"createdAt": fmt.Sprintf("%04d", s.rev)}
	for k, v := range fields {
		row[k] = v
	}
	s.rows[id], s.order = row, append(s.order, id)
	return s.record(id), nil
}

func (s *memStore) Load(ref values.Ref) (values.Record, error) {
	if _, ok := s.rows[ref.ID]; !ok {
		return values.Record{}, fmt.Errorf("mem: no record %s", ref)
	}
	return s.record(ref.ID), nil
}

func (s *memStore) Query(spec values.QuerySpec) (values.RecordSet, error) {
	recs := make([]values.Record, 0, len(s.order))
	// Newest first, so the test proves the subsystem's own ordering.
	for _, id := range slices.Backward(s.order) {
		recs = append(recs, s.record(id))
	}
	set := values.NewRecordSet(recs, s)
	if spec.SortBy != "" {
		set = set.SortBy(spec.SortBy, spec.Desc)
	}
	return set, nil
}

func (s *memStore) Related(values.Ref, string) ([]values.Record, error) { return nil, nil }
func (s *memStore) Schema(kind string) (values.Schema, bool)            { return s.schema, kind == messaging.Kind }
func (s *memStore) Rev() int64                                          { return s.rev }

func (s *memStore) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	row, ok := s.rows[ref.ID]
	if !ok {
		return values.SaveResult{}, fmt.Errorf("mem: no record %s", ref)
	}
	changed := make([]string, 0, len(fields))
	for k, v := range fields {
		row[k] = v
		changed = append(changed, k)
	}
	s.rev++
	return values.NewSaveResult(s.record(ref.ID), s.rev, changed), nil
}

func (s *memStore) Relate(string, values.Ref, values.Ref) (values.SaveResult, error) {
	return values.SaveResult{}, nil
}
func (s *memStore) Unrelate(string, values.Ref, values.Ref) (values.SaveResult, error) {
	return values.SaveResult{}, nil
}
func (s *memStore) Archive(values.Ref) (values.SaveResult, error) { return values.SaveResult{}, nil }
func (s *memStore) Restore(values.Ref) (values.SaveResult, error) { return values.SaveResult{}, nil }

func open(kinds ...string) *messaging.Messaging {
	store := newMemStore(kinds...)
	return messaging.New(store, store)
}

func subjects(set values.RecordSet) []string {
	out := make([]string, 0, set.Len())
	for _, rec := range set.Items() {
		out = append(out, rec.Field("subject").DisplayText())
	}
	return out
}

func mustSend(t *testing.T, m *messaging.Messaging, from, to, kind, body string) values.Record {
	t.Helper()
	rec, err := m.Send(from, to, kind, body, values.Ref{})
	if err != nil {
		t.Fatalf("Send %q: %v", body, err)
	}
	return rec
}

func TestSendRecordsAMessage(t *testing.T) {
	m := open("note", "request")
	lane := values.Ref{Kind: "lane", ID: "l1"}
	rec, err := m.Send("pane:a", " b ", "request", "\n## Please review\nthe diff is ready", lane)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	raw := rec.Raw()
	if raw["subject"] != "Please review" || raw["msgKind"] != "request" || raw["thread"] != "" {
		t.Errorf("raw = %v", raw)
	}
	if raw["toPane"] != (values.Ref{Kind: "pane", ID: "b"}) || raw["fromPane"] != (values.Ref{Kind: "pane", ID: "a"}) || raw["lane"] != lane {
		t.Errorf("refs = %v %v %v", raw["toPane"], raw["fromPane"], raw["lane"])
	}

	bare := mustSend(t, m, "", "b", "", strings.Repeat("x", 100))
	raw = bare.Raw()
	if _, has := raw["fromPane"]; has {
		t.Error("an empty sender was stored as a reference")
	}
	if _, has := raw["msgKind"]; has {
		t.Error("an empty kind should be left to the noun's default")
	}
	if got := []rune(raw["subject"].(string)); len(got) != 72 || got[71] != '…' {
		t.Errorf("long subject = %d runes", len(got))
	}

	if _, err := m.Send("a", "", "note", "x", values.Ref{}); err == nil {
		t.Error("Send with no recipient succeeded")
	}
	if _, err := m.Send("a", "b", "shout", "x", values.Ref{}); err == nil || !strings.Contains(err.Error(), "note, request") {
		t.Errorf("Send with an undeclared kind = %v", err)
	}
	if _, err := open().Send("a", "b", "shout", "x", values.Ref{}); err != nil {
		t.Errorf("a schema with no choices should take any kind: %v", err)
	}
}

func TestInboxAckReplyThread(t *testing.T) {
	m := open("note", "request")
	first := mustSend(t, m, "a", "b", "request", "first")
	mustSend(t, m, "a", "c", "note", "for c")
	mustSend(t, m, "c", "b", "note", "second")

	inbox, err := m.Inbox("pane:b", true)
	if err != nil || !slices.Equal(subjects(inbox), []string{"first", "second"}) {
		t.Fatalf("inbox b = %v %v (oldest first)", subjects(inbox), err)
	}
	if _, err := m.Inbox("", true); err == nil {
		t.Error("Inbox with no pane succeeded")
	}

	res, err := m.Ack(first.Ref().String())
	if err != nil {
		t.Fatalf("Ack: %v", err)
	}
	if res.Record().Field("readAt").IsZero() || !slices.Equal(res.ChangedFields(), []string{"readAt"}) {
		t.Errorf("ack = %v %v", res.Record().Raw(), res.ChangedFields())
	}
	if unread, _ := m.Inbox("b", true); !slices.Equal(subjects(unread), []string{"second"}) {
		t.Errorf("unread b = %v", subjects(unread))
	}
	if all, _ := m.Inbox("b", false); all.Len() != 2 {
		t.Errorf("all b = %v", subjects(all))
	}
	if _, err := m.Ack("nope"); err == nil {
		t.Error("Ack of an unknown message succeeded")
	}
	if _, err := m.Ack(" "); err == nil {
		t.Error("Ack of an empty id succeeded")
	}

	reply, err := m.Reply(first.Ref().ID, "b", "done")
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	raw := reply.Raw()
	if raw["toPane"] != (values.Ref{Kind: "pane", ID: "a"}) || raw["fromPane"] != (values.Ref{Kind: "pane", ID: "b"}) {
		t.Errorf("reply route = %v -> %v", raw["fromPane"], raw["toPane"])
	}
	if raw["thread"] != first.Ref().ID || raw["subject"] != "Re: first" || raw["msgKind"] != "request" {
		t.Errorf("reply = %v", raw)
	}
	again, err := m.Reply(reply.Ref().ID, "a", "thanks")
	if err != nil || again.Raw()["subject"] != "Re: first" || again.Raw()["thread"] != first.Ref().ID {
		t.Errorf("reply to a reply = %v %v", again.Raw(), err)
	}
	thread, err := m.Thread(again.Ref().ID)
	if err != nil || !slices.Equal(subjects(thread), []string{"first", "Re: first", "Re: first"}) {
		t.Errorf("thread = %v %v", subjects(thread), err)
	}
	if inbox, _ := m.Inbox("a", true); !slices.Equal(subjects(inbox), []string{"Re: first"}) {
		t.Errorf("inbox a = %v", subjects(inbox))
	}
	if _, err := m.Reply("nope", "b", "x"); err == nil {
		t.Error("Reply to an unknown message succeeded")
	}
	orphan := mustSend(t, m, "", "b", "note", "from nobody")
	if _, err := m.Reply(orphan.Ref().ID, "b", "x"); err == nil {
		t.Error("Reply to a message with no sender succeeded")
	}
}

func TestNamedInstances(t *testing.T) {
	if _, err := messaging.Inbox("b", true); err == nil {
		t.Error("shorthand with no default instance succeeded")
	}
	messaging.Register("mem", open("note"))
	t.Cleanup(func() { messaging.Remove("mem") })
	if _, ok := messaging.Get("mem"); !ok || !slices.Contains(messaging.Keys(), "mem") {
		t.Fatalf("mem not registered: %v", messaging.Keys())
	}

	messaging.Register("", open("note"))
	t.Cleanup(func() { messaging.Remove(messaging.DefaultKey) })
	rec, err := messaging.Send("a", "b", "note", "hello", values.Ref{})
	if err != nil {
		t.Fatalf("shorthand Send: %v", err)
	}
	if inbox, err := messaging.Inbox("b", true); err != nil || inbox.Len() != 1 {
		t.Errorf("shorthand Inbox = %d %v", inbox.Len(), err)
	}
	if _, err := messaging.Reply(rec.Ref().ID, "b", "hi"); err != nil {
		t.Errorf("shorthand Reply: %v", err)
	}
	if thread, err := messaging.Thread(rec.Ref().ID); err != nil || thread.Len() != 2 {
		t.Errorf("shorthand Thread = %d %v", thread.Len(), err)
	}
	if _, err := messaging.Ack(rec.Ref().ID); err != nil {
		t.Errorf("shorthand Ack: %v", err)
	}
	if inbox, _ := messaging.Inbox("b", true); inbox.Len() != 0 {
		t.Errorf("after ack, unread = %d", inbox.Len())
	}
}
