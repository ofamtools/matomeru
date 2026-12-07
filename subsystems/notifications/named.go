package notifications

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the feed used by the package shorthand.
const DefaultKey = values.DefaultKey

var instances = values.NewNamed("notifications", New)

// Register associates inst with key and returns inst.
func Register(key string, inst *Notifications) *Notifications { return instances.Register(key, inst) }

// Get looks up a named feed. An empty key selects the default.
func Get(key string) (*Notifications, bool) { return instances.Get(key) }

// Remove drops a named feed.
func Remove(key string) bool { return instances.Remove(key) }

// Keys returns the registered names in sorted order.
func Keys() []string { return instances.Keys() }

// Push adds a toast to the default feed.
func Push(t values.Toast) { instances.MustDefault().Push(t) }

// Error adds an error toast to the default feed.
func Error(err error) { instances.MustDefault().Error(err) }

// Active snapshots the default feed.
func Active() []values.Toast { return instances.MustDefault().Active() }

// UnreadCount returns the unread count for the default feed.
func UnreadCount() int { return instances.MustDefault().UnreadCount() }

// Dismiss removes a toast from the default feed.
func Dismiss(index int) { instances.MustDefault().Dismiss(index) }

// MarkRead marks the default feed as read.
func MarkRead() { instances.MustDefault().MarkRead() }

// Clear empties the default feed.
func Clear() { instances.MustDefault().Clear() }

// Empty reports whether the default feed has no active toasts.
func Empty() bool { return instances.MustDefault().Empty() }
