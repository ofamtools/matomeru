package events

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance used by package-level operations.
const DefaultKey = values.DefaultKey

var instances = values.NewNamed[Events]("events", New)

// Register puts inst under key (DefaultKey when key is empty).
func Register(key string, inst *Events) *Events { return instances.Register(key, inst) }

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Events, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether it existed.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists registered keys in sorted order.
func Keys() []string { return instances.Keys() }

// Subscribe registers fn on the default bus.
func Subscribe(t string, fn func(Event)) string { return instances.MustDefault().Subscribe(t, fn) }

// Unsubscribe removes subID from the default bus.
func Unsubscribe(subID string) bool { return instances.MustDefault().Unsubscribe(subID) }

// Emit publishes ev on the default bus.
func Emit(ev Event) []HookRule { return instances.MustDefault().Emit(ev) }

// RegisterRule registers r on the default bus.
func RegisterRule(r HookRule) { instances.MustDefault().RegisterRule(r) }

// RulesFor returns matching rules from the default bus.
func RulesFor(topic string) []HookRule { return instances.MustDefault().RulesFor(topic) }

// History returns recorded events from the default bus.
func History() []Event { return instances.MustDefault().History() }
