package messaging

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named Messaging instances of this process.
var instances = values.NewNamed[Messaging]("messaging", nil)

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Messaging, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *Messaging) { instances.Register(key, inst) }

// Send is Messaging.Send on the DefaultKey instance.
func Send(fromPane, toPane, kind, body string, laneRef values.Ref) (values.Record, error) {
	m, err := instances.Default()
	if err != nil {
		return values.Record{}, err
	}
	return m.Send(fromPane, toPane, kind, body, laneRef)
}

// Inbox is Messaging.Inbox on the DefaultKey instance.
func Inbox(paneID string, unreadOnly bool) (values.RecordSet, error) {
	m, err := instances.Default()
	if err != nil {
		return values.RecordSet{}, err
	}
	return m.Inbox(paneID, unreadOnly)
}

// Ack is Messaging.Ack on the DefaultKey instance.
func Ack(messageID string) (values.SaveResult, error) {
	m, err := instances.Default()
	if err != nil {
		return values.SaveResult{}, err
	}
	return m.Ack(messageID)
}

// Reply is Messaging.Reply on the DefaultKey instance.
func Reply(messageID, fromPane, body string) (values.Record, error) {
	m, err := instances.Default()
	if err != nil {
		return values.Record{}, err
	}
	return m.Reply(messageID, fromPane, body)
}

// Thread is Messaging.Thread on the DefaultKey instance.
func Thread(messageID string) (values.RecordSet, error) {
	m, err := instances.Default()
	if err != nil {
		return values.RecordSet{}, err
	}
	return m.Thread(messageID)
}
