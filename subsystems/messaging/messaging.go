// Package messaging is the clean-room messaging subsystem: the mailbox
// between panes, as records of the message noun. It reads and creates them
// through the handles of subsystems/values, so it works over any record
// store. A message is recorded first: an unknown pane or lane is kept as a
// plain reference, never a reason to refuse it.
package messaging

import "ofam.dev/matomeru/subsystems/values"

// Messaging is the messaging subsystem's entry point: Send, Inbox, Ack and
// Reply over the message noun.
type Messaging struct {
	engine *engine
}

// New returns the messaging subsystem reading messages through reader and
// creating them through creator.
func New(reader values.GraphReader, creator values.RecordCreator) *Messaging {
	return &Messaging{engine: newEngine(reader, creator)}
}

// Send records a message of kind (the noun's default when empty) from
// fromPane to toPane about laneRef. fromPane and laneRef may be empty.
func (m *Messaging) Send(fromPane, toPane, kind, body string, laneRef values.Ref) (values.Record, error) {
	return m.engine.Send(draft{from: fromPane, to: toPane, kind: kind, body: body, lane: laneRef})
}

// Inbox returns the messages addressed to paneID, oldest first: the
// unacknowledged ones when unreadOnly, else all of them.
func (m *Messaging) Inbox(paneID string, unreadOnly bool) (values.RecordSet, error) {
	return m.engine.Inbox(paneID, unreadOnly)
}

// Ack stamps message messageID as read now.
func (m *Messaging) Ack(messageID string) (values.SaveResult, error) {
	return m.engine.Ack(messageID)
}

// Reply records fromPane's answer to message messageID: it goes back to the
// original sender, on the same thread and lane.
func (m *Messaging) Reply(messageID, fromPane, body string) (values.Record, error) {
	return m.engine.Reply(messageID, fromPane, body)
}

// Thread returns every message of the thread message messageID belongs to,
// oldest first.
func (m *Messaging) Thread(messageID string) (values.RecordSet, error) {
	return m.engine.Thread(messageID)
}
