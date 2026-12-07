package events

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strconv"
	"sync"
)

//go:embed hooks.json
var embeddedHooks []byte

type subscription struct {
	id    string
	topic string
	fn    func(Event)
}

func newSubscription(id, topic string, fn func(Event)) subscription {
	return subscription{id: id, topic: topic, fn: fn}
}

func (s subscription) hasID(id string) bool { return s.id == id }

func (s subscription) deliver(ev Event) {
	if s.fn != nil && (s.topic == ev.Topic || s.topic == "*") {
		s.fn(ev.copy())
	}
}

type engine struct {
	mu          sync.RWMutex
	nextID      uint64
	subscribers []subscription
	rules       []HookRule
	events      []Event
}

func newEngine() *engine {
	var config struct {
		Rules []HookRule `json:"rules"`
	}
	if err := json.Unmarshal(embeddedHooks, &config); err != nil {
		panic("events: invalid embedded hooks.json: " + err.Error())
	}
	return &engine{rules: config.Rules}
}

func (e *engine) subscribe(topic string, fn func(Event)) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nextID++
	id := strconv.FormatUint(e.nextID, 10)
	e.subscribers = append(e.subscribers, newSubscription(id, topic, fn))
	return id
}

func (e *engine) unsubscribe(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := slices.IndexFunc(e.subscribers, func(s subscription) bool { return s.hasID(id) })
	if i < 0 {
		return false
	}
	e.subscribers = slices.Delete(e.subscribers, i, i+1)
	return true
}

func (e *engine) emit(ev Event) []HookRule {
	ev = ev.copy()
	rules, subscribers := e.record(ev)
	deliver(subscribers, []Event{ev})
	return rules
}

func (e *engine) dispatch(batch []Event) {
	e.mu.RLock()
	subscribers := slices.Clone(e.subscribers)
	e.mu.RUnlock()
	deliver(subscribers, batch)
}

func deliver(subscribers []subscription, batch []Event) {
	for _, ev := range batch {
		for _, subscriber := range subscribers {
			subscriber.deliver(ev)
		}
	}
}

func (e *engine) record(ev Event) ([]HookRule, []subscription) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, ev)
	var matching []HookRule
	kept := e.rules[:0]
	for _, rule := range e.rules {
		if rule.matches(ev.Topic) {
			matching = append(matching, rule.copy())
			if !rule.Persistent {
				continue
			}
		}
		kept = append(kept, rule)
	}
	clear(e.rules[len(kept):])
	e.rules = kept
	return matching, slices.Clone(e.subscribers)
}

func (e *engine) registerRule(rule HookRule) {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := slices.IndexFunc(e.rules, func(r HookRule) bool { return r.ID == rule.ID })
	if i >= 0 {
		e.rules[i] = rule.copy()
		return
	}
	e.rules = append(e.rules, rule.copy())
}

func (e *engine) rulesFor(topic string) []HookRule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var matching []HookRule
	for _, rule := range e.rules {
		if rule.matches(topic) {
			matching = append(matching, rule.copy())
		}
	}
	return matching
}

func (e *engine) history() []Event {
	e.mu.RLock()
	defer e.mu.RUnlock()
	history := make([]Event, len(e.events))
	for i, ev := range e.events {
		history[i] = ev.copy()
	}
	return history
}
