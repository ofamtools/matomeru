package caching

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the cache used by the package shorthand.
const DefaultKey = values.DefaultKey

var caches = values.NewNamed("caching", func() *Caching { return New(Policy{}) })

// Register associates inst with key and returns inst.
func Register(key string, inst *Caching) *Caching { return caches.Register(key, inst) }

// Get looks up a named cache. An empty key selects the default.
func Get(key string) (*Caching, bool) { return caches.Get(key) }

// Remove drops a named cache.
func Remove(key string) bool { return caches.Remove(key) }

// Keys returns the registered names in sorted order.
func Keys() []string { return caches.Keys() }

// Lookup gets a value from the default cache.
func Lookup(key string) (any, bool) { return caches.MustDefault().Get(key) }

// Put stores a value in the default cache.
func Put(key string, val any, tags ...string) { caches.MustDefault().Put(key, val, tags...) }

type loader = func() (any, error)

// GetOrLoad looks up or loads a value in the default cache.
func GetOrLoad(key string, fn loader) (any, error) { return caches.MustDefault().GetOrLoad(key, fn) }

// Has checks for a value in the default cache.
func Has(key string) bool { return caches.MustDefault().Has(key) }

// SyncRev updates the revision of the default cache.
func SyncRev(rev int64) bool { return caches.MustDefault().SyncRev(rev) }

// Invalidate removes tagged values from the default cache.
func Invalidate(tag string) { caches.MustDefault().Invalidate(tag) }

// Delete discards a key from the default cache.
func Delete(key string) { caches.MustDefault().Delete(key) }

// Clear discards values from the default cache.
func Clear() { caches.MustDefault().Clear() }

// Len returns the number of live entries in the default cache.
func Len() int { return caches.MustDefault().Len() }

// Rev returns the revision of the default cache.
func Rev() int64 { return caches.MustDefault().Rev() }
