package messaging

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"ofam.dev/matomeru/subsystems/values"
)

// The message noun and the properties the mailbox reads and writes.
const (
	Kind = "message"

	fieldSubject = "subject"
	fieldBody    = "body"
	fieldKind    = "msgKind"
	fieldFrom    = "fromPane"
	fieldTo      = "toPane"
	fieldLane    = "lane"
	fieldThread  = "thread"
	fieldReadAt  = "readAt"
	fieldCreated = "createdAt"

	paneKind        = "pane"
	subjectMaxRunes = 72
)

// engine runs the mailbox over a record reader and creator.
type engine struct {
	reader  values.GraphReader
	creator values.RecordCreator
	now     func() time.Time
}

func newEngine(reader values.GraphReader, creator values.RecordCreator) *engine {
	return &engine{reader: reader, creator: creator, now: time.Now}
}

// draft is one message about to be recorded.
type draft struct {
	from, to, kind, body string
	subject, thread      string
	lane                 values.Ref
}

// fields are the record properties of d.
func (d draft) fields() values.Map {
	f := values.Map{
		fieldSubject: d.subjectLine(),
		fieldBody:    d.body,
		fieldTo:      values.Ref{Kind: paneKind, ID: d.to},
		fieldThread:  d.thread,
	}
	if d.kind != "" {
		f[fieldKind] = d.kind
	}
	if d.from != "" {
		f[fieldFrom] = values.Ref{Kind: paneKind, ID: d.from}
	}
	if !d.lane.IsZero() {
		f[fieldLane] = d.lane
	}
	return f
}

// subjectLine is d's subject, or the first line of its body with text.
func (d draft) subjectLine() string {
	if d.subject != "" {
		return d.subject
	}
	for raw := range strings.SplitSeq(d.body, "\n") {
		line := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(raw), "#*- "))
		if line == "" {
			continue
		}
		if rs := []rune(line); len(rs) > subjectMaxRunes {
			return strings.TrimSpace(string(rs[:subjectMaxRunes-1])) + "…"
		}
		return line
	}
	return d.kind
}

func (e *engine) Send(d draft) (values.Record, error) {
	d.from, d.to, d.kind = paneID(d.from), paneID(d.to), strings.TrimSpace(d.kind)
	if d.to == "" {
		return values.Record{}, errors.New("messaging: recipient pane is required")
	}
	if err := e.checkKind(d.kind); err != nil {
		return values.Record{}, err
	}
	rec, err := e.creator.Create(Kind, d.fields())
	if err != nil {
		return values.Record{}, fmt.Errorf("messaging: send to %s: %w", d.to, err)
	}
	return rec, nil
}

// checkKind holds kind to the choices the message noun's schema declares;
// a schema that declares none takes any kind.
func (e *engine) checkKind(kind string) error {
	schema, _ := e.reader.Schema(Kind)
	def, _ := schema.FieldDef(fieldKind)
	if kind == "" || len(def.Choices) == 0 {
		return nil
	}
	names := make([]string, 0, len(def.Choices))
	for _, c := range def.Choices {
		if c.Value == kind {
			return nil
		}
		names = append(names, c.Value)
	}
	return fmt.Errorf("messaging: kind %q is not one of %s", kind, strings.Join(names, ", "))
}

func (e *engine) Inbox(pane string, unreadOnly bool) (values.RecordSet, error) {
	pane = paneID(pane)
	if pane == "" {
		return values.RecordSet{}, errors.New("messaging: inbox pane is required")
	}
	return e.messages(func(rec values.Record) bool {
		return refID(rec, fieldTo) == pane && (!unreadOnly || rec.Field(fieldReadAt).IsZero())
	})
}

// messages returns the messages keep accepts, oldest first.
func (e *engine) messages(keep func(values.Record) bool) (values.RecordSet, error) {
	set, err := e.reader.Query(values.QuerySpec{Kind: Kind, SortBy: fieldCreated})
	if err != nil {
		return values.RecordSet{}, fmt.Errorf("messaging: query: %w", err)
	}
	var kept []values.Record
	for _, rec := range set.Items() {
		if keep(rec) {
			kept = append(kept, rec)
		}
	}
	return values.NewRecordSet(kept, e.reader), nil
}

func (e *engine) load(messageID string) (values.Record, error) {
	id := strings.TrimPrefix(strings.TrimSpace(messageID), Kind+":")
	if id == "" {
		return values.Record{}, errors.New("messaging: message id is required")
	}
	rec, err := e.reader.Load(values.Ref{Kind: Kind, ID: id})
	if err != nil {
		return values.Record{}, fmt.Errorf("messaging: message %s: %w", id, err)
	}
	return rec, nil
}

func (e *engine) Ack(messageID string) (values.SaveResult, error) {
	rec, err := e.load(messageID)
	if err != nil {
		return values.SaveResult{}, err
	}
	return rec.Set(fieldReadAt, e.now().UTC().Format(time.RFC3339Nano))
}

func (e *engine) Reply(messageID, fromPane, body string) (values.Record, error) {
	orig, err := e.load(messageID)
	if err != nil {
		return values.Record{}, err
	}
	lane, _ := orig.Field(fieldLane).AsRef()
	return e.Send(draft{
		from: fromPane, to: refID(orig, fieldFrom), body: body, lane: lane,
		kind:    orig.Field(fieldKind).DisplayText(),
		thread:  threadOf(orig),
		subject: "Re: " + strings.TrimPrefix(orig.Field(fieldSubject).DisplayText(), "Re: "),
	})
}

func (e *engine) Thread(messageID string) (values.RecordSet, error) {
	orig, err := e.load(messageID)
	if err != nil {
		return values.RecordSet{}, err
	}
	thread := threadOf(orig)
	return e.messages(func(rec values.Record) bool { return threadOf(rec) == thread })
}

// threadOf is rec's thread key: its own id when it starts a thread.
func threadOf(rec values.Record) string {
	if t := strings.TrimSpace(rec.Field(fieldThread).DisplayText()); t != "" {
		return t
	}
	return rec.Ref().ID
}

// paneID is a pane's id, given bare or as "pane:id".
func paneID(pane string) string {
	return strings.TrimPrefix(strings.TrimSpace(pane), paneKind+":")
}

// refID is the id of the record rec's field refers to.
func refID(rec values.Record, field string) string {
	if ref, ok := rec.Field(field).AsRef(); ok {
		return ref.ID
	}
	return paneID(rec.Field(field).DisplayText())
}
