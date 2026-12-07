package caching

import (
	"container/list"
	"slices"
	"sync"
	"time"
)

type engine struct {
	mu       sync.RWMutex
	policy   Policy
	revision int64
	entries  map[string]entry
	recency  list.List
	loads    map[string]*cacheLoad
}

func newEngine(policy Policy) *engine {
	return &engine{
		policy:  policy,
		entries: make(map[string]entry),
		loads:   make(map[string]*cacheLoad),
	}
}

func (e *engine) get(key string) (any, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lookup(key, time.Now())
}

func (e *engine) lookup(key string, now time.Time) (any, bool) {
	item, ok := e.entries[key]
	if !ok {
		return nil, false
	}
	if item.expired(now) {
		e.removeEntry(key)
		return nil, false
	}
	e.recency.MoveToFront(item.position())
	return item.value(), true
}

func (e *engine) has(key string) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	item, ok := e.entries[key]
	return ok && !item.expired(time.Now())
}

func (e *engine) put(key string, val any, tags []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.loads, key)
	e.store(key, val, tags)
}

func (e *engine) store(key string, val any, tags []string) {
	now := time.Now()
	e.removeEntry(key)
	e.entries[key] = newEntry(val, tags, e.policy.expiresAt(now), e.recency.PushFront(key))
	if !e.policy.overCapacity(len(e.entries)) {
		return
	}
	e.purgeExpired(now)
	if e.policy.overCapacity(len(e.entries)) {
		oldest := e.recency.Remove(e.recency.Back()).(string)
		delete(e.entries, oldest)
	}
}

func (e *engine) getOrLoad(key string, load func() (any, error)) (any, error) {
	value, hit, pending := e.findOrStartLoad(key, load)
	if hit {
		return value, nil
	}
	return pending.result()
}

func (e *engine) findOrStartLoad(key string, load func() (any, error)) (any, bool, *cacheLoad) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if value, ok := e.lookup(key, time.Now()); ok {
		return value, true, nil
	}
	pending := e.loads[key]
	if pending == nil {
		pending = newCacheLoad(func(current *cacheLoad) (any, error) {
			defer e.forgetLoad(key, current)
			value, err := load()
			if err == nil {
				e.storeLoaded(key, current, value)
			}
			return value, err
		})
		e.loads[key] = pending
	}
	return nil, false, pending
}

func (e *engine) storeLoaded(key string, load *cacheLoad, val any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.loads[key] == load {
		delete(e.loads, key)
		e.store(key, val, nil)
	}
}

func (e *engine) forgetLoad(key string, load *cacheLoad) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.loads[key] == load {
		delete(e.loads, key)
	}
}

func (e *engine) syncRev(rev int64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.revision == rev {
		return false
	}
	e.revision = rev
	e.reset()
	return true
}

func (e *engine) invalidate(tag string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for key, item := range e.entries {
		if item.tagged(tag) {
			e.removeEntry(key)
		}
	}
}

func (e *engine) delete(key string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.loads, key)
	e.removeEntry(key)
}

func (e *engine) clear() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reset()
}

func (e *engine) reset() {
	clear(e.entries)
	clear(e.loads)
	e.recency.Init()
}

func (e *engine) removeEntry(key string) {
	if item, ok := e.entries[key]; ok {
		e.recency.Remove(item.position())
		delete(e.entries, key)
	}
}

func (e *engine) len() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.purgeExpired(time.Now())
	return len(e.entries)
}

func (e *engine) purgeExpired(now time.Time) {
	if !e.policy.hasTTL() {
		return
	}
	for key, item := range e.entries {
		if item.expired(now) {
			e.removeEntry(key)
		}
	}
}

func (e *engine) rev() int64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.revision
}

type entry struct {
	val      any
	tags     []string
	deadline time.Time
	element  *list.Element
}

func newEntry(val any, tags []string, deadline time.Time, element *list.Element) entry {
	return entry{val: val, tags: slices.Clone(tags), deadline: deadline, element: element}
}

func (i entry) value() any                 { return i.val }
func (i entry) position() *list.Element    { return i.element }
func (i entry) tagged(tag string) bool     { return slices.Contains(i.tags, tag) }
func (i entry) expired(now time.Time) bool { return !i.deadline.IsZero() && !now.Before(i.deadline) }

type cacheLoad struct {
	run func() (any, error)
}

func newCacheLoad(run func(*cacheLoad) (any, error)) *cacheLoad {
	load := &cacheLoad{}
	load.run = sync.OnceValues(func() (any, error) { return run(load) })
	return load
}

func (l *cacheLoad) result() (any, error) { return l.run() }
