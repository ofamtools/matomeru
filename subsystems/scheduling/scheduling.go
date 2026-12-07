// Package scheduling manages deadlines and debounce tokens.
package scheduling

import "time"

// Scheduling tracks concurrent deadlines for independent keys. Construct it with New.
type Scheduling struct {
	engine *engine
}

// New creates an empty scheduler.
func New() *Scheduling { return &Scheduling{engine: newEngine()} }

// After replaces the deadline for key and returns a fresh token. A
// nonpositive delay is due immediately. The caller delivers the timer callback.
func (s *Scheduling) After(key string, delay time.Duration) uint64 {
	return s.engine.after(key, delay)
}

// Matches reports whether token still belongs to key and its deadline is due.
// It is a read: use Cancel to remove a handled token.
func (s *Scheduling) Matches(key string, token uint64) bool { return s.engine.matches(key, token) }

// Cancel removes the supplied token if it still owns a deadline.
func (s *Scheduling) Cancel(token uint64) { s.engine.cancel(token) }

// Pending returns outstanding keys in sorted order, including due keys.
func (s *Scheduling) Pending() []string { return s.engine.pending() }

// Clear removes all deadlines and keeps tokens unique across later schedules.
func (s *Scheduling) Clear() { s.engine.clear() }
