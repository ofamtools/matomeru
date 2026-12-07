// Package caching provides a bounded, revision-aware cache for reusable values.
package caching

// Caching is an independent, concurrent cache. Construct it with New.
type Caching struct {
	engine *engine
}

// New creates an empty cache governed by policy.
func New(policy Policy) *Caching { return &Caching{engine: newEngine(policy)} }

// Get returns a live value and makes it the most recently used entry.
func (c *Caching) Get(key string) (any, bool) { return c.engine.get(key) }

// Put stores a value with the supplied invalidation tags.
func (c *Caching) Put(key string, val any, tags ...string) { c.engine.put(key, val, tags) }

// GetOrLoad returns a live value or shares one in-progress load for the key.
// Other misses for the key wait for the loader to return.
// Loaded values carry no tags. Loader errors are returned without caching them.
// A superseded load can return its result to its callers but cannot store it.
func (c *Caching) GetOrLoad(key string, load func() (any, error)) (any, error) {
	return c.engine.getOrLoad(key, load)
}

// Has reports whether key has a live value without changing its recency.
func (c *Caching) Has(key string) bool { return c.engine.has(key) }

// SyncRev clears the cache and reports true when rev differs from Rev.
func (c *Caching) SyncRev(rev int64) bool { return c.engine.syncRev(rev) }

// Invalidate removes values carrying tag.
func (c *Caching) Invalidate(tag string) { c.engine.invalidate(tag) }

// Delete discards a key and supersedes any in-progress load for it.
func (c *Caching) Delete(key string) { c.engine.delete(key) }

// Clear discards all cached values and supersedes all in-progress loads.
func (c *Caching) Clear() { c.engine.clear() }

// Len returns the number of live entries.
func (c *Caching) Len() int { return c.engine.len() }

// Rev returns the current revision, initially zero.
func (c *Caching) Rev() int64 { return c.engine.rev() }
