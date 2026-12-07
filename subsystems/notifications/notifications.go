// Package notifications provides concurrent transient notices and immutable queues.
package notifications

import "ofam.dev/matomeru/subsystems/values"

// Notifications is an independent, concurrent notification feed. Construct it with New.
type Notifications struct {
	engine *engine
}

// New creates an empty notification feed.
func New() *Notifications { return &Notifications{engine: newEngine()} }

// Push adds t as the newest unread toast.
func (n *Notifications) Push(t values.Toast) { n.engine.push(t) }

// Error adds an unread error toast for a non-nil err.
func (n *Notifications) Error(err error) { n.engine.pushError(err) }

// Active returns a snapshot of active toasts, oldest first.
func (n *Notifications) Active() []values.Toast { return n.engine.active() }

// UnreadCount returns the number of active unread toasts.
func (n *Notifications) UnreadCount() int { return n.engine.unreadCount() }

// Dismiss removes the toast at index in the current active order.
func (n *Notifications) Dismiss(index int) { n.engine.dismiss(index) }

// MarkRead marks all active toasts as read.
func (n *Notifications) MarkRead() { n.engine.markRead() }

// Clear removes all toasts and resets the unread count.
func (n *Notifications) Clear() { n.engine.clear() }

// Empty reports whether the feed has no active toasts.
func (n *Notifications) Empty() bool { return n.engine.empty() }

// ToastQueue is the immutable toast queue shared with screen values.
type ToastQueue = values.ToastQueue

// NewQueue creates an empty toast queue.
func NewQueue() ToastQueue { return ToastQueue{} }

// ErrorToast converts err into a toast. A nil error yields the zero toast.
func ErrorToast(err error) values.Toast { return values.ErrorToast(err) }
