// Package notifications provides concurrent transient notices and immutable queues.
package notifications

import (
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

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

// ToastQueue is an immutable, oldest-first queue of toast values.
type ToastQueue struct {
	items []values.Toast
}

// NewQueue creates an empty toast queue.
func NewQueue() ToastQueue { return ToastQueue{} }

// Push returns the queue with t appended.
func (q ToastQueue) Push(t values.Toast) ToastQueue {
	q.items = append(slices.Clone(q.items), t)
	return q
}

// Error returns the queue with an error toast appended for a non-nil err.
func (q ToastQueue) Error(err error) ToastQueue {
	if err == nil {
		return q
	}
	return q.Push(errorToast(err))
}

// Clear returns an empty queue.
func (q ToastQueue) Clear() ToastQueue { return NewQueue() }

// Active returns a caller-owned snapshot.
func (q ToastQueue) Active() []values.Toast { return slices.Clone(q.items) }

// Empty reports whether the queue has no toasts.
func (q ToastQueue) Empty() bool { return q.Len() == 0 }

// Len returns the number of toasts.
func (q ToastQueue) Len() int { return len(q.items) }

func (q ToastQueue) dismiss(index int) ToastQueue {
	q.items = slices.Delete(slices.Clone(q.items), index, index+1)
	return q
}

func errorToast(err error) values.Toast {
	return values.Toast{Message: err.Error(), Tone: "error"}
}
