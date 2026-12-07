package scheduling

import (
	"maps"
	"slices"
	"sync"
	"time"
)

type engine struct {
	mu        sync.RWMutex
	lastToken uint64
	tokens    map[string]uint64
	deadlines map[uint64]deadline
}

func newEngine() *engine {
	return &engine{tokens: make(map[string]uint64), deadlines: make(map[uint64]deadline)}
}

func (e *engine) after(key string, delay time.Duration) uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.deadlines, e.tokens[key])
	e.lastToken++
	token := e.lastToken
	e.tokens[key] = token
	e.deadlines[token] = newDeadline(key, time.Now().Add(delay))
	return token
}

func (e *engine) matches(key string, token uint64) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	item, ok := e.deadlines[token]
	return ok && item.key() == key && item.due(time.Now())
}

func (e *engine) cancel(token uint64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if item, ok := e.deadlines[token]; ok {
		delete(e.tokens, item.key())
		delete(e.deadlines, token)
	}
}

func (e *engine) pending() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return slices.Sorted(maps.Keys(e.tokens))
}

func (e *engine) clear() {
	e.mu.Lock()
	defer e.mu.Unlock()
	clear(e.tokens)
	clear(e.deadlines)
}

type deadline struct {
	name string
	at   time.Time
}

func newDeadline(key string, at time.Time) deadline { return deadline{name: key, at: at} }
func (d deadline) key() string                      { return d.name }
func (d deadline) due(now time.Time) bool           { return !now.Before(d.at) }
