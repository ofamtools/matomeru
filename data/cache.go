package data

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"ofam.dev/ochazuke/core"
)

// CmdCacheFetched is the command a FetchEffect's result arrives as, unless
// the caller names another: its "slot" argument is the effect's slot, its
// "value" the Snapshot and its "error" the fetch's error.
const CmdCacheFetched = "cache.fetched"

// Snapshot is what a ReadCache holds for one key: the items last fetched,
// how many there are in all, and whether they are known to be out of date.
type Snapshot struct {
	Items     []Record  `json:"items"`
	Total     int       `json:"total"`
	Stale     bool      `json:"stale"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Generation grows by one each time the key is filled, so a reader can
	// tell a new answer from the one it already drew.
	Generation uint64 `json:"generation"`
	// Props are the field names the items hold a value in, sorted: kept
	// when the items are put, so a reader learns which properties a served
	// noun's records carry without going through them again.
	Props []string `json:"props,omitempty"`
}

// ReadCache keeps the last answer of slow reads (an external tool's query)
// by key, so the UI draws at once from what it has and fetches off the UI
// loop. It is safe for concurrent use; its zero value is ready.
type ReadCache struct {
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	mu      sync.RWMutex
	entries map[string]Snapshot
	puts    uint64
}

// NewReadCache returns an empty cache.
func NewReadCache() *ReadCache { return &ReadCache{} }

func (c *ReadCache) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Get returns a copy of the snapshot of key. It reports false for a key
// that was never filled.
func (c *ReadCache) Get(key string) (Snapshot, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	snap, ok := c.entries[key]
	snap.Items = slices.Clone(snap.Items)
	return snap, ok
}

// MarkStale notes that key's items are out of date. They stay readable
// until the next Put. It reports whether the key was there.
func (c *ReadCache) MarkStale(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	snap, ok := c.entries[key]
	if ok {
		snap.Stale = true
		c.entries[key] = snap
	}
	return ok
}

// Put fills key with fresh items and returns the new snapshot.
func (c *ReadCache) Put(key string, items []Record, total int) Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]Snapshot{}
	}
	snap := Snapshot{Items: slices.Clone(items), Total: total, UpdatedAt: c.now(), Generation: c.entries[key].Generation + 1,
		Props: heldProps(items)}
	c.entries[key] = snap
	c.puts++
	snap.Items = slices.Clone(snap.Items)
	return snap
}

// heldProps are the field names items hold a non-empty value in, sorted.
func heldProps(items []Record) []string {
	seen := map[string]bool{}
	for _, rec := range items {
		for name, v := range rec.MergedFields() {
			if !seen[name] && heldValue(v) {
				seen[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// heldValue reports whether v holds a value the way the prop tallies count
// one: not nil, not an empty string, list or object; false is a value.
func heldValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case []string:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// Revision grows by one each time any key is filled, so a view memoized
// over what the cache holds (a tab titled by a sourced record) can tell it
// must draw again.
func (c *ReadCache) Revision() uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.puts
}

// Generation is how many times key was filled (0: never). A reader that
// stamps itself with it moves exactly when that key's answer did.
func (c *ReadCache) Generation(key string) uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.entries[key].Generation
}

// Props are the field names the items of key held a value in when they were
// put (Snapshot.Props); nil for a key never filled.
func (c *ReadCache) Props(key string) []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.Clone(c.entries[key].Props)
}

// Drop forgets key.
func (c *ReadCache) Drop(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

// Keys returns the keys held, sorted.
func (c *ReadCache) Keys() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]string, 0, len(c.entries))
	for k := range c.entries {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// FetchEffect returns the effect that fills key by running fn off the UI
// loop. A newer effect in the same slot cancels this one: fn's context is
// cancelled and what it returns is not stored. The result arrives as the
// command CmdCacheFetched carrying the new Snapshot; a fetch that fails
// leaves the old items in place and marks them stale.
func (c *ReadCache) FetchEffect(slot, key string, fn func(ctx context.Context) ([]Record, int, error)) core.AsyncEffect {
	return core.AsyncEffect{Slot: slot, Command: CmdCacheFetched, Run: func(ctx context.Context) (any, error) {
		items, total, err := fn(ctx)
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr // superseded: the newer fetch owns the key
		}
		if err != nil {
			c.MarkStale(key)
			return nil, err
		}
		return c.Put(key, items, total), nil
	}}
}
