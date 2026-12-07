// Package events distributes runtime events and resolves declarative hooks.
package events

import (
	"maps"
	"strings"
	"time"

	"ofam.dev/matomeru/subsystems/values"
)

// Event describes an occurrence on Topic. The bus copies the Payload map.
// Values nested in Payload retain their original references.
type Event struct {
	Topic   string     `json:"topic"`
	Subject values.Ref `json:"subject"`
	Payload values.Map `json:"payload"`
	At      time.Time  `json:"at"`
}

// HookRule describes an action for an event topic or a comma-separated topic
// list. A topic of "*" matches every event. Persistent rules remain registered
// after they match. The bus copies the Args map and retains references
// to its nested values.
type HookRule struct {
	ID         string      `json:"id"`
	On         string      `json:"on"`
	Action     string      `json:"action"`
	Args       values.Args `json:"args"`
	Persistent bool        `json:"persistent"`
}

func (ev Event) copy() Event {
	ev.Payload = maps.Clone(ev.Payload)
	return ev
}

func (r HookRule) matches(topic string) bool {
	for on := range strings.SplitSeq(r.On, ",") {
		on = strings.TrimSpace(on)
		if on == topic || on == "*" {
			return true
		}
	}
	return false
}

func (r HookRule) copy() HookRule {
	r.Args = maps.Clone(r.Args)
	return r
}

// Events is the runtime event bus and hook registry.
type Events struct {
	engine *engine
}

// New constructs a bus with its embedded hook rules.
func New() *Events { return &Events{engine: newEngine()} }

// Subscribe registers fn for topic ("*" for any topic) and returns its ID.
func (e *Events) Subscribe(topic string, fn func(Event)) string { return e.engine.subscribe(topic, fn) }

// Unsubscribe removes the subscription with subID and reports whether it existed.
func (e *Events) Unsubscribe(subID string) bool { return e.engine.unsubscribe(subID) }

// Emit records ev, delivers it to subscribers in registration order, and
// returns matching rules for the caller to dispatch. One-shot rules are
// consumed atomically when the event is recorded. Concurrent Emit calls can
// deliver to the same subscriber concurrently.
func (e *Events) Emit(ev Event) []HookRule { return e.engine.emit(ev) }

// Dispatch delivers a batch in order to one snapshot of the subscribers.
// Delivery is synchronous and does not record history or consume hook rules.
func (e *Events) Dispatch(batch ...Event) { e.engine.dispatch(batch) }

// RegisterRule adds r or replaces an existing rule with its ID.
func (e *Events) RegisterRule(r HookRule) { e.engine.registerRule(r) }

// RulesFor returns the registered rules matching topic in registration order.
func (e *Events) RulesFor(topic string) []HookRule { return e.engine.rulesFor(topic) }

// History returns all recorded events, oldest first.
func (e *Events) History() []Event { return e.engine.history() }
