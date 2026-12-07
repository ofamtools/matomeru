package caching

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestCapacityAndInvalidation(t *testing.T) {
	cache := New(Policy{MaxEntries: 2})
	tags := []string{"collection", "shared"}
	cache.Put("a", nil, tags...)
	tags[0] = "changed"
	cache.Put("b", 2)

	if val, ok := cache.Get("a"); !ok || val != nil {
		t.Fatalf("stored nil: (%v, %t)", val, ok)
	}
	cache.Put("c", 3, "shared")
	if cache.Has("b") || !cache.Has("a") || !cache.Has("c") || cache.Len() != 2 {
		t.Fatal("insertion did not evict the least recently used entry")
	}

	cache.Invalidate("collection")
	if cache.Has("a") || !cache.Has("c") {
		t.Fatal("tag invalidation did not remove only matching entries")
	}

	if cache.SyncRev(0) || !cache.Has("c") {
		t.Fatal("same revision changed cache contents")
	}
	if !cache.SyncRev(17) || cache.Rev() != 17 || cache.Len() != 0 {
		t.Fatal("new revision did not invalidate the cache")
	}

	cache.Put("one", 1)
	cache.Put("two", 2)
	cache.Has("one")
	cache.Put("three", 3)
	if cache.Has("one") {
		t.Fatal("membership check changed recency")
	}
	cache.Delete("two")
	if cache.Has("two") || cache.Len() != 1 {
		t.Fatal("deletion did not remove the key")
	}
	cache.Clear()
	if cache.Len() != 0 || cache.Rev() != 17 {
		t.Fatal("clear changed revision or retained an entry")
	}
}

func TestTTL(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := New(Policy{TTL: time.Minute})
		cache.Put("first", 1)
		time.Sleep(30 * time.Second)
		if value, ok := cache.Get("first"); value != 1 || !ok {
			t.Fatalf("live entry returned (%v, %t)", value, ok)
		}
		cache.Put("second", 2)
		time.Sleep(30 * time.Second)
		if value, ok := cache.Get("first"); value != nil || ok {
			t.Fatalf("expired entry returned (%v, %t)", value, ok)
		}
		if !cache.Has("second") || cache.Len() != 1 {
			t.Fatal("live entry missing")
		}
		time.Sleep(30 * time.Second)
		if cache.Has("second") || cache.Len() != 0 {
			t.Fatal("expired entry counted as live")
		}
	})
}

func TestConcurrentLoadAndRetry(t *testing.T) {
	cache := New(Policy{})
	var reads atomic.Int32
	var workers sync.WaitGroup
	for range 32 {
		workers.Go(func() {
			value, err := cache.GetOrLoad("shared", func() (any, error) {
				reads.Add(1)
				return "loaded", nil
			})
			if err != nil || value != "loaded" {
				t.Errorf("load returned (%v, %v)", value, err)
			}
		})
	}
	workers.Wait()
	if reads.Load() != 1 {
		t.Fatalf("ran loader %d times", reads.Load())
	}

	want := errors.New("read failed")
	if _, err := cache.GetOrLoad("retry", func() (any, error) { return nil, want }); !errors.Is(err, want) {
		t.Fatalf("load error: %v", err)
	}
	if cache.Has("retry") {
		t.Fatal("cached a failed load")
	}
	if value, err := cache.GetOrLoad("retry", func() (any, error) { return 42, nil }); value != 42 || err != nil {
		t.Fatalf("retry returned (%v, %v)", value, err)
	}
}

func TestSupersededLoadCannotRestoreStaleValue(t *testing.T) {
	for _, change := range []struct {
		name  string
		apply func(*Caching)
	}{
		{"revision", func(c *Caching) { c.SyncRev(1) }},
		{"clear", (*Caching).Clear},
		{"delete", func(c *Caching) { c.Delete("key") }},
		{"put", func(c *Caching) { c.Put("key", "fresh") }},
	} {
		t.Run(change.name, func(t *testing.T) {
			cache := New(Policy{})
			started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			go func() {
				defer close(done)
				_, _ = cache.GetOrLoad("key", func() (any, error) {
					close(started)
					<-release
					return "stale", nil
				})
			}()
			<-started
			change.apply(cache)
			fresh, err := cache.GetOrLoad("key", func() (any, error) { return "fresh", nil })
			close(release)
			<-done

			if fresh != "fresh" || err != nil {
				t.Fatalf("new reader returned (%v, %v)", fresh, err)
			}
			if value, ok := cache.Get("key"); !ok || value != "fresh" {
				t.Fatalf("cache after stale completion: (%v, %t)", value, ok)
			}
		})
	}
}

func TestPanickingLoadCanBeRetried(t *testing.T) {
	cache := New(Policy{})
	func() {
		defer func() {
			if recovered := recover(); recovered != "loader panic" {
				t.Fatalf("recovered %v, want loader panic", recovered)
			}
		}()
		_, _ = cache.GetOrLoad("key", func() (any, error) { panic("loader panic") })
	}()
	if value, err := cache.GetOrLoad("key", func() (any, error) { return 42, nil }); value != 42 || err != nil {
		t.Fatalf("retry returned (%v, %v)", value, err)
	}
}

func TestNamedInstances(t *testing.T) {
	named := Register("named-test", New(Policy{}))
	defaultCache := Register(DefaultKey, New(Policy{}))
	t.Cleanup(func() {
		Remove("named-test")
		Remove(DefaultKey)
	})

	Put("key", "default")
	if got, ok := Lookup("key"); !ok || got != "default" || named.Has("key") || !defaultCache.Has("key") {
		t.Fatal("default and named caches did not stay independent")
	}
	if got, ok := Get("named-test"); !ok || got != named || !slices.Contains(Keys(), "named-test") {
		t.Fatal("registered name was not discoverable")
	}
	if !Remove("named-test") || Remove("named-test") {
		t.Fatal("removal did not reflect whether the name was registered")
	}
}
