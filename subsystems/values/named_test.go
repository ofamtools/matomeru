package values

import (
	"slices"
	"sync"
	"testing"
)

// TestNamedBuildsDefaultOnce races first access to a self-building set and
// checks every caller got the one instance.
func TestNamedBuildsDefaultOnce(t *testing.T) {
	builds := 0
	set := NewNamed("demo", func() *int { builds++; return new(int) })
	got := make([]*int, 16)
	var wg sync.WaitGroup
	for i := range got {
		wg.Add(1)
		go func() { defer wg.Done(); got[i] = set.MustDefault() }()
	}
	wg.Wait()
	if builds != 1 || slices.ContainsFunc(got, func(p *int) bool { return p != got[0] }) {
		t.Errorf("default built %d times, want one shared instance", builds)
	}
}

// TestNamedRegisterRemoveKeys covers the key bookkeeping: an empty key is
// DefaultKey, keys list sorted, and a set with no builder reports a missing
// default as an error.
func TestNamedRegisterRemoveKeys(t *testing.T) {
	set := NewNamed[int]("demo", nil)
	if _, err := set.Default(); err == nil {
		t.Error("Default() on an empty set gave no error")
	}
	set.Register("zeta", new(int))
	first := set.Register("", new(int))
	if got, ok := set.Get(DefaultKey); !ok || got != first {
		t.Error(`Register("") did not land under DefaultKey`)
	}
	if got := set.Keys(); !slices.Equal(got, []string{"default", "zeta"}) {
		t.Errorf("Keys() = %v, want [default zeta]", got)
	}
	if !set.Remove("zeta") || set.Remove("zeta") {
		t.Error("Remove did not report true once and then false")
	}
}
