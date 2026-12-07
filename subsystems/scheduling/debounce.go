package scheduling

import (
	"time"

	"ofam.dev/matomeru/subsystems/values"
)

// DebounceGate is an immutable request for work after a stable selection.
type DebounceGate = values.DebounceGate

// NewDebounce creates a disarmed gate with the supplied delay.
func NewDebounce(delay time.Duration) DebounceGate { return values.NewDebounce(delay) }

// IsPending reports whether g has a request.
func IsPending(g DebounceGate) bool { return g.IsPending() }

// Matches reports whether key and token identify g's current request.
func Matches(g DebounceGate, key string, token uint64) bool { return g.Matches(key, token) }

// DeliverImmediate runs effects without a positive delay, in order, and returns
// the remaining effects for the host to schedule.
func DeliverImmediate(effects []values.Effect, deliver func(values.Effect)) []values.Effect {
	var delayed []values.Effect
	for _, effect := range effects {
		if effect.Delay > 0 {
			delayed = append(delayed, effect)
		} else {
			deliver(effect)
		}
	}
	return delayed
}
