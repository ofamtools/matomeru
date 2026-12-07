package scheduling

import (
	"fmt"
	"time"

	"ofam.dev/matomeru/subsystems/values"
)

// DebounceGate is an immutable request for work after a stable selection.
type DebounceGate struct {
	delay   time.Duration
	pending bool
	want    string
	token   uint64
	count   int
}

// NewDebounce creates a disarmed gate with the supplied delay.
func NewDebounce(delay time.Duration) DebounceGate { return DebounceGate{delay: delay} }

// Arm returns a gate for key and advances the token, even for the same key.
func (g DebounceGate) Arm(key string, count int) DebounceGate {
	g.pending, g.want, g.count = true, key, count
	g.token++
	return g
}

// Disarm drops the pending request and preserves the token sequence.
func (g DebounceGate) Disarm() DebounceGate {
	g.pending, g.want, g.count = false, "", 0
	return g
}

// IsPending reports whether the gate has a request.
func (g DebounceGate) IsPending() bool { return g.pending }

// IsArmedFor reports whether this gate is waiting on key.
func (g DebounceGate) IsArmedFor(key string) bool { return g.IsPending() && g.Want() == key }

// Matches reports whether key and token identify the current request.
func (g DebounceGate) Matches(key string, token uint64) bool {
	return g.IsArmedFor(key) && g.Token() == token
}

// Want returns the pending key.
func (g DebounceGate) Want() string { return g.want }

// Token returns the most recently assigned token.
func (g DebounceGate) Token() uint64 { return g.token }

// Count returns the pending request's known record count.
func (g DebounceGate) Count() int { return g.count }

// Delay returns the gate's configured delay.
func (g DebounceGate) Delay() time.Duration { return g.delay }

// Effect describes delivery of the pending request, or the zero effect when disarmed.
func (g DebounceGate) Effect(nodeID string) values.Effect {
	if !g.IsPending() {
		return values.Effect{}
	}
	return values.Effect{
		Kind:   values.EffectPreviewSettle,
		NodeID: nodeID,
		Delay:  g.Delay(),
		Token:  g.Token(),
		Ref:    values.Ref{Kind: g.Want()},
	}
}

// LoadingLabel describes a pending request with its known record count.
func (g DebounceGate) LoadingLabel() string {
	if !g.IsPending() {
		return ""
	}
	return fmt.Sprintf("Loading %s (%s records)...", g.Want(), values.FormatCount(g.Count()))
}

// IsPending reports whether g has a request.
func IsPending(g DebounceGate) bool { return g.IsPending() }

// Matches reports whether key and token identify g's current request.
func Matches(g DebounceGate, key string, token uint64) bool { return g.Matches(key, token) }
