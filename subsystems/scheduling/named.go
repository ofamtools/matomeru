package scheduling

import (
	"time"

	"ofam.dev/matomeru/subsystems/values"
)

// DefaultKey names the scheduler used by the package shorthand.
const DefaultKey = values.DefaultKey

var instances = values.NewNamed("scheduling", New)

// Register associates inst with key and returns inst.
func Register(key string, inst *Scheduling) *Scheduling { return instances.Register(key, inst) }

// Get looks up a named scheduler. An empty key selects the default.
func Get(key string) (*Scheduling, bool) { return instances.Get(key) }

// Remove drops a named scheduler.
func Remove(key string) bool { return instances.Remove(key) }

// Keys returns the registered names in sorted order.
func Keys() []string { return instances.Keys() }

// After replaces the deadline for key in the default scheduler.
func After(key string, delay time.Duration) uint64 { return instances.MustDefault().After(key, delay) }

// MatchesTimer checks the default scheduler for a due token.
func MatchesTimer(key string, token uint64) bool { return instances.MustDefault().Matches(key, token) }

// Cancel removes a token from the default scheduler.
func Cancel(token uint64) { instances.MustDefault().Cancel(token) }

// Pending lists outstanding keys in the default scheduler.
func Pending() []string { return instances.MustDefault().Pending() }

// Clear drops all deadlines in the default scheduler.
func Clear() { instances.MustDefault().Clear() }
