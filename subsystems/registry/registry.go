// Package registry is the noun-instance registry: it knows every noun kind,
// builds instances of them, tracks the live ones by Ref, and pages through
// them (live in memory, or lazily from an external source).
package registry

import (
	"fmt"
	"sort"
	"sync"

	"ofam.dev/matomeru/subsystems/values"
)

// sourceChunk is how many instances AllForKind asks a source for at a time.
const sourceChunk = 200

// Builder makes one instance of a kind from props.
type Builder func(props values.Map) (values.Instance, error)

// Source reads one slice of a kind's instances from outside the registry
// (offset is 0-based) and reports the total number it holds.
type Source func(offset, limit int) (items []values.Instance, total int, err error)

// bucket is the live catalog of one kind: its instances in the order they
// were first tracked.
type bucket struct {
	order []values.Ref
	byRef map[values.Ref]values.Instance
}

// Engine is the registry aggregate. All state is private and guarded by mu;
// builders and sources are always called with the lock released.
type Engine struct {
	mu       sync.RWMutex
	builders map[string]Builder
	sources  map[string]Source
	live     map[string]*bucket
}

// New returns an empty registry.
func New() *Engine {
	return &Engine{
		builders: map[string]Builder{},
		sources:  map[string]Source{},
		live:     map[string]*bucket{},
	}
}

// Register sets the builder for kind, which makes kind known to Kinds.
func (e *Engine) Register(kind string, build Builder) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.builders[kind] = build
}

// RegisterSource sets the lazy external source for kind, which makes kind
// known to Kinds.
func (e *Engine) RegisterSource(kind string, src Source) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sources[kind] = src
}

// Make builds an instance of kind from props, tracks it and returns it.
func (e *Engine) Make(kind string, props values.Map) (values.Instance, error) {
	e.mu.RLock()
	build := e.builders[kind]
	e.mu.RUnlock()
	if build == nil {
		return nil, fmt.Errorf("registry: no builder for kind %q", kind)
	}
	inst, err := build(props)
	if err != nil {
		return nil, fmt.Errorf("registry: make %q: %w", kind, err)
	}
	if inst == nil {
		return nil, fmt.Errorf("registry: make %q: builder returned no instance", kind)
	}
	e.Track(inst)
	return inst, nil
}

// Track puts inst in the live slot of its Ref. A later snapshot of the same
// Ref replaces the earlier one in place, so only the newest is ever held.
func (e *Engine) Track(inst values.Instance) {
	if inst == nil {
		return
	}
	ref := inst.Ref()
	e.mu.Lock()
	defer e.mu.Unlock()
	b := e.live[ref.Kind]
	if b == nil {
		b = &bucket{byRef: map[values.Ref]values.Instance{}}
		e.live[ref.Kind] = b
	}
	if _, ok := b.byRef[ref]; !ok {
		b.order = append(b.order, ref)
	}
	b.byRef[ref] = inst
}

// Release drops the live instance ref names and reports whether it was held.
func (e *Engine) Release(ref values.Ref) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := e.live[ref.Kind]
	if b == nil {
		return false
	}
	if _, ok := b.byRef[ref]; !ok {
		return false
	}
	delete(b.byRef, ref)
	for i, r := range b.order {
		if r == ref {
			b.order = append(b.order[:i:i], b.order[i+1:]...)
			break
		}
	}
	if len(b.order) == 0 {
		delete(e.live, ref.Kind)
	}
	return true
}

// Get returns the live instance ref names.
func (e *Engine) Get(ref values.Ref) (values.Instance, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	b := e.live[ref.Kind]
	if b == nil {
		return nil, false
	}
	inst, ok := b.byRef[ref]
	return inst, ok
}

// Kinds lists every known kind once, sorted: each kind with a builder, a
// source or a live instance.
func (e *Engine) Kinds() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	set := map[string]bool{}
	for kind := range e.builders {
		set[kind] = true
	}
	for kind := range e.sources {
		set[kind] = true
	}
	for kind := range e.live {
		set[kind] = true
	}
	kinds := make([]string, 0, len(set))
	for kind := range set {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	return kinds
}

// ActiveKinds lists, sorted, the kinds that have at least one instance: a
// live one, or one in the kind's source. A source that fails counts as empty.
func (e *Engine) ActiveKinds() []string {
	var active []string
	for _, kc := range e.Counts() {
		if kc.Count > 0 {
			active = append(active, kc.Kind)
		}
	}
	return active
}

// Counts returns the instance count of every known kind, sorted by kind. A
// source that fails counts only the kind's live instances.
func (e *Engine) Counts() []values.KindCount {
	kinds := e.Kinds()
	counts := make([]values.KindCount, 0, len(kinds))
	for _, kind := range kinds {
		counts = append(counts, values.KindCount{Kind: kind, Count: e.count(kind)})
	}
	return counts
}

// count is how many instances kind has. With no live instances the source's
// own total answers; otherwise live and source are merged so one Ref held in
// both is counted once.
func (e *Engine) count(kind string) int {
	src, live := e.snapshot(kind)
	if src == nil {
		return len(live)
	}
	if len(live) == 0 {
		_, total, err := src(0, 1)
		if err != nil {
			return 0
		}
		return total
	}
	all, err := e.AllForKind(kind)
	if err != nil {
		return len(live)
	}
	return len(all)
}

// snapshot copies kind's source and live instances (in tracked order) out
// from under the lock.
func (e *Engine) snapshot(kind string) (Source, []values.Instance) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	b := e.live[kind]
	if b == nil {
		return e.sources[kind], nil
	}
	live := make([]values.Instance, 0, len(b.order))
	for _, ref := range b.order {
		live = append(live, b.byRef[ref])
	}
	return e.sources[kind], live
}

// AllForKind returns every instance of kind: the source's instances in the
// source's order, then the live instances the source does not hold, in
// tracked order. Where both hold a Ref, the live snapshot is the one returned.
func (e *Engine) AllForKind(kind string) ([]values.Instance, error) {
	src, live := e.snapshot(kind)
	if src == nil {
		return live, nil
	}
	stored, err := drain(src)
	if err != nil {
		return nil, fmt.Errorf("registry: all %q: %w", kind, err)
	}
	return merge(stored, live), nil
}

// drain reads a whole source, a chunk at a time.
func drain(src Source) ([]values.Instance, error) {
	var all []values.Instance
	for {
		items, total, err := src(len(all), sourceChunk)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) == 0 || len(all) >= total {
			return all, nil
		}
	}
}

// merge lists stored first and then the live instances stored lacks; a
// stored instance with a live snapshot of the same Ref gives way to it.
func merge(stored, live []values.Instance) []values.Instance {
	liveByRef := make(map[values.Ref]values.Instance, len(live))
	for _, inst := range live {
		liveByRef[inst.Ref()] = inst
	}
	seen := make(map[values.Ref]bool, len(stored))
	out := make([]values.Instance, 0, len(stored)+len(live))
	for _, inst := range stored {
		ref := inst.Ref()
		if seen[ref] {
			continue
		}
		seen[ref] = true
		if fresh, ok := liveByRef[ref]; ok {
			inst = fresh
		}
		out = append(out, inst)
	}
	for _, inst := range live {
		if !seen[inst.Ref()] {
			out = append(out, inst)
		}
	}
	return out
}

// PageForKind returns page 1 of kind's instances, pageSize to a page
// (values.DefaultPageSize when pageSize <= 0). The PagedSet keeps a private
// fetch into this registry, so every page it turns to is read fresh.
func (e *Engine) PageForKind(kind string, pageSize int) (values.PagedSet, error) {
	return values.NewPagedSet(kind, pageSize, func(offset, limit int) ([]values.Instance, int, error) {
		return e.fetchPage(kind, offset, limit)
	})
}

// fetchPage reads one page of kind. A source with no live instances beside
// it is asked for just that page; otherwise the page is cut from the merged
// list AllForKind returns.
func (e *Engine) fetchPage(kind string, offset, limit int) ([]values.Instance, int, error) {
	src, live := e.snapshot(kind)
	if src != nil && len(live) == 0 {
		return src(offset, limit)
	}
	all := live
	if src != nil {
		merged, err := e.AllForKind(kind)
		if err != nil {
			return nil, 0, err
		}
		all = merged
	}
	return slice(all, offset, limit), len(all), nil
}

// slice cuts the window [offset, offset+limit) out of all.
func slice(all []values.Instance, offset, limit int) []values.Instance {
	if offset < 0 {
		offset = 0
	}
	if offset >= len(all) || limit <= 0 {
		return nil
	}
	end := min(offset+limit, len(all))
	return all[offset:end:end]
}
