package notifications

import (
	"sync"

	"ofam.dev/matomeru/subsystems/values"
)

type engine struct {
	mu     sync.RWMutex
	queue  ToastQueue
	unread int
}

func newEngine() *engine { return &engine{queue: NewQueue()} }

func (e *engine) push(t values.Toast) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.queue = e.queue.Push(t)
	e.unread++
}

func (e *engine) pushError(err error) {
	if err != nil {
		e.push(errorToast(err))
	}
}

func (e *engine) active() []values.Toast {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.queue.Active()
}

func (e *engine) unreadCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.unread
}

func (e *engine) dismiss(index int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	size := e.queue.Len()
	if index < 0 || index >= size {
		return
	}
	// The unread toasts are always the newest entries.
	if index >= size-e.unread {
		e.unread--
	}
	e.queue = e.queue.dismiss(index)
}

func (e *engine) markRead() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.unread = 0
}

func (e *engine) clear() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.queue = e.queue.Clear()
	e.unread = 0
}

func (e *engine) empty() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.queue.Empty()
}
