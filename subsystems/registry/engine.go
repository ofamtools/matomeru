package registry

import (
	"fmt"
	"slices"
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

// LiveBucket is the live catalog of one kind: its instances in the order they
// were first tracked. The registry serializes access to the bucket.
type LiveBucket struct {
	order []values.Ref
	byRef map[values.Ref]values.Instance
}

// engine is the registry aggregate. All state is private and guarded by mu;
// builders and sources are always called with the lock released.
type engine struct {
	mu       sync.RWMutex
	builders map[string]Builder
	sources  map[string]Source
	live     map[string]*LiveBucket
}

// newEngine returns an empty registry engine.
func newEngine() *engine {
	return &engine{
		builders: map[string]Builder{},
		sources:  map[string]Source{},
		live:     map[string]*LiveBucket{},
	}
}

// Register sets the builder for kind, which makes kind known to Kinds.
func (e *engine) Register(kind string, build Builder) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.builders[kind] = build
}

// RegisterSource sets the lazy external source for kind, which makes kind
// known to Kinds.
func (e *engine) RegisterSource(kind string, src Source) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sources[kind] = src
}

// Make builds an instance of kind from props, tracks it and returns it.
func (e *engine) Make(kind string, props values.Map) (values.Instance, error) {
	build, err := e.lookupBuilder(kind)
	if err != nil {
		return nil, err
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

func (e *engine) lookupBuilder(kind string) (Builder, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if build := e.builders[kind]; build != nil {
		return build, nil
	}
	return nil, fmt.Errorf("registry: no builder for kind %q", kind)
}

// Track puts inst in the live slot of its Ref. A later snapshot of the same
// Ref replaces the earlier one in place, so only the newest is ever held.
func (e *engine) Track(inst values.Instance) {
	if inst == nil {
		return
	}
	ref := inst.Ref()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.bucketFor(ref.Kind).Put(ref, inst)
}

// bucketFor returns or creates a bucket while e.mu is held.
func (e *engine) bucketFor(kind string) *LiveBucket {
	b := e.live[kind]
	if b == nil {
		b = &LiveBucket{}
		e.live[kind] = b
	}
	return b
}

// Release drops the live instance ref names and reports whether it was held.
func (e *engine) Release(ref values.Ref) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := e.live[ref.Kind]
	if !b.Remove(ref) {
		return false
	}
	if b.Empty() {
		delete(e.live, ref.Kind)
	}
	return true
}

// Get returns the live instance ref names.
func (e *engine) Get(ref values.Ref) (values.Instance, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.live[ref.Kind].Get(ref)
}

// Put tracks inst using the reference read before taking the registry lock.
func (b *LiveBucket) Put(ref values.Ref, inst values.Instance) {
	if b.byRef == nil {
		b.byRef = map[values.Ref]values.Instance{}
	}
	if _, ok := b.byRef[ref]; !ok {
		b.order = append(b.order, ref)
	}
	b.byRef[ref] = inst
}

// Remove drops a tracked instance and reports whether it existed.
func (b *LiveBucket) Remove(ref values.Ref) bool {
	if _, ok := b.Get(ref); !ok {
		return false
	}
	delete(b.byRef, ref)
	i := slices.Index(b.order, ref)
	b.order = slices.Delete(b.order, i, i+1)
	return true
}

// Get returns the latest tracked instance of ref.
func (b *LiveBucket) Get(ref values.Ref) (values.Instance, bool) {
	if b == nil {
		return nil, false
	}
	inst, ok := b.byRef[ref]
	return inst, ok
}

// Snapshot copies the tracked instances in first-tracked order.
func (b *LiveBucket) Snapshot() []values.Instance {
	if b.Empty() {
		return nil
	}
	live := make([]values.Instance, 0, len(b.order))
	for _, ref := range b.order {
		live = append(live, b.byRef[ref])
	}
	return live
}

// Empty reports whether the bucket holds any instances.
func (b *LiveBucket) Empty() bool { return b == nil || len(b.order) == 0 }

// Kinds lists every known kind once, sorted: each kind with a builder, a
// source or a live instance.
func (e *engine) Kinds() []string {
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
func (e *engine) ActiveKinds() []string {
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
func (e *engine) Counts() []values.KindCount {
	kinds := e.Kinds()
	counts := make([]values.KindCount, 0, len(kinds))
	for _, kind := range kinds {
		counts = append(counts, values.KindCount{Kind: kind, Count: e.count(kind)})
	}
	return counts
}

func (e *engine) count(kind string) int { return e.merger(kind).Count() }

// AllForKind returns the source and live instances of kind in merged order.
func (e *engine) AllForKind(kind string) ([]values.Instance, error) {
	return e.merger(kind).All()
}

// merger snapshots the source and live instances under one lock.
func (e *engine) merger(kind string) InstanceMerger {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return newInstanceMerger(kind, e.sources[kind], e.live[kind].Snapshot())
}

// InstanceMerger combines a kind's external source with a live snapshot.
type InstanceMerger struct {
	kind string
	src  Source
	live []values.Instance
}

func newInstanceMerger(kind string, src Source, live []values.Instance) InstanceMerger {
	return InstanceMerger{kind: kind, src: src, live: live}
}

// All returns the source order followed by live-only instances in tracked
// order. Where both hold a Ref, the live snapshot is the one returned.
func (m InstanceMerger) All() ([]values.Instance, error) {
	if m.src == nil {
		return m.live, nil
	}
	stored, err := drain(m.src)
	if err != nil {
		return nil, fmt.Errorf("registry: all %q: %w", m.kind, err)
	}
	return m.Merge(stored), nil
}

// Count uses the source's total when it can and counts only live instances
// if the source fails.
func (m InstanceMerger) Count() int {
	if m.src == nil {
		return len(m.live)
	}
	if len(m.live) == 0 {
		_, total, err := m.src(0, 1)
		if err != nil {
			return 0
		}
		return total
	}
	all, err := m.All()
	if err != nil {
		return len(m.live)
	}
	return len(all)
}

// Page reads one slice directly from a standalone source, or cuts a slice
// from the live and stored instances after merging.
func (m InstanceMerger) Page(offset, limit int) ([]values.Instance, int, error) {
	if m.src != nil && len(m.live) == 0 {
		return m.src(offset, limit)
	}
	all, err := m.All()
	if err != nil {
		return nil, 0, err
	}
	return slice(all, offset, limit), len(all), nil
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

// Merge overlays live instances onto stored and appends live-only instances.
func (m InstanceMerger) Merge(stored []values.Instance) []values.Instance {
	liveByRef := make(map[values.Ref]values.Instance, len(m.live))
	for _, inst := range m.live {
		liveByRef[inst.Ref()] = inst
	}
	seen := make(map[values.Ref]bool, len(stored))
	out := make([]values.Instance, 0, len(stored)+len(m.live))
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
	for _, inst := range m.live {
		if !seen[inst.Ref()] {
			out = append(out, inst)
		}
	}
	return out
}

// PageForKind returns page 1 of kind's instances, pageSize to a page
// (values.DefaultPageSize when pageSize <= 0). The PagedSet keeps a private
// fetch into this registry, so every page it turns to is read fresh.
func (e *engine) PageForKind(kind string, pageSize int) (values.PagedSet, error) {
	return values.NewPagedSet(kind, pageSize, func(offset, limit int) ([]values.Instance, int, error) {
		return e.fetchPage(kind, offset, limit)
	})
}

func (e *engine) fetchPage(kind string, offset, limit int) ([]values.Instance, int, error) {
	return e.merger(kind).Page(offset, limit)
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
