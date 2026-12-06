package values

import (
	"fmt"
	"slices"
	"sync"
)

// DefaultKey names the instance a subsystem package's shorthand functions use.
const DefaultKey = "default"

// Named is a thread-safe set of one subsystem's instances keyed by name. Each
// subsystem package keeps one, so callers reach an instance by key or, through
// the package's shorthand functions, the one under DefaultKey.
type Named[T any] struct {
	mu        sync.RWMutex
	subsystem string
	items     map[string]*T
	build     func() *T
}

// NewNamed returns an empty set for subsystem. A non-nil build makes the
// DefaultKey instance on first access, so the subsystem needs no setup.
func NewNamed[T any](subsystem string, build func() *T) *Named[T] {
	return &Named[T]{subsystem: subsystem, items: map[string]*T{}, build: build}
}

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance, and returns inst.
func (n *Named[T]) Register(key string, inst *T) *T {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.items[keyOrDefault(key)] = inst
	return inst
}

// Get returns the instance under key (DefaultKey when key is empty).
func (n *Named[T]) Get(key string) (*T, bool) {
	key = keyOrDefault(key)
	n.mu.RLock()
	inst := n.items[key]
	n.mu.RUnlock()
	if inst == nil && key == DefaultKey && n.build != nil {
		inst = n.buildDefault()
	}
	return inst, inst != nil
}

// buildDefault makes the DefaultKey instance unless another caller just did.
func (n *Named[T]) buildDefault() *T {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.items[DefaultKey] == nil {
		n.items[DefaultKey] = n.build()
	}
	return n.items[DefaultKey]
}

// Default returns the DefaultKey instance, or an error naming the subsystem
// when none is registered and the set cannot build one.
func (n *Named[T]) Default() (*T, error) {
	inst, ok := n.Get(DefaultKey)
	if !ok {
		return nil, fmt.Errorf("%s: no %q instance registered (call %s.Register first)", n.subsystem, DefaultKey, n.subsystem)
	}
	return inst, nil
}

// MustDefault is Default for a set that builds its own DefaultKey instance.
func (n *Named[T]) MustDefault() *T {
	inst, _ := n.Get(DefaultKey)
	return inst
}

// Remove drops the instance under key and reports whether there was one.
func (n *Named[T]) Remove(key string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	key = keyOrDefault(key)
	had := n.items[key] != nil
	delete(n.items, key)
	return had
}

// Keys lists the registered keys, sorted.
func (n *Named[T]) Keys() []string {
	n.mu.RLock()
	defer n.mu.RUnlock()
	keys := make([]string, 0, len(n.items))
	for key, inst := range n.items {
		if inst != nil {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// keyOrDefault is key, or DefaultKey when key is empty.
func keyOrDefault(key string) string {
	if key == "" {
		return DefaultKey
	}
	return key
}
