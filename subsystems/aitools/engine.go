package aitools

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"ofam.dev/matomeru/subsystems/values"
)

// engine holds every tool, run and artifact this subsystem knows, in memory,
// and the settings it discovers, runs and opens with.
type engine struct {
	scanMu     sync.Mutex
	mu         sync.RWMutex
	cfg        settings
	rows       map[values.Ref]values.Map
	order      map[string][]values.Ref
	edges      map[values.Ref][]values.Ref
	launching  map[values.Ref]bool
	rev        int64
	seq        int
	discovered bool
}

func newEngine(cfg settings) *engine {
	return &engine{
		cfg: cfg, rows: make(map[values.Ref]values.Map), order: make(map[string][]values.Ref),
		edges: make(map[values.Ref][]values.Ref), launching: make(map[values.Ref]bool),
	}
}

// put stores fields under ref (new refs go last in their kind's order) and
// grows the revision. The caller holds mu.
func (e *engine) put(ref values.Ref, fields values.Map) {
	if _, ok := e.rows[ref]; !ok {
		e.order[ref.Kind] = append(e.order[ref.Kind], ref)
	}
	e.rows[ref] = cloneFields(fields)
	e.rev++
}

// nextID returns a fresh id with prefix. The caller holds mu.
func (e *engine) nextID(prefix string) string {
	e.seq++
	return fmt.Sprintf("%s%d", prefix, e.seq)
}

// row returns a copy of ref's stored fields.
func (e *engine) row(ref values.Ref) (values.Map, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	fields, ok := e.rows[ref]
	return maps.Clone(fields), ok
}

// record is ref's stored fields as a record.
func (e *engine) record(ref values.Ref, fields values.Map) values.Record {
	schema, _ := e.Schema(ref.Kind)
	return values.NewRecord(ref, schema, cloneFields(fields), e, e)
}

func cloneFields(fields values.Map) values.Map {
	out := maps.Clone(fields)
	for name, value := range fields {
		if items, ok := value.([]string); ok {
			out[name] = slices.Clone(items)
		}
	}
	return out
}

// stored returns every stored record of kind, in insertion order.
func (e *engine) stored(kind string) []values.Record {
	e.mu.RLock()
	refs := slices.Clone(e.order[kind])
	rows := make([]values.Map, len(refs))
	for i, ref := range refs {
		rows[i] = maps.Clone(e.rows[ref])
	}
	e.mu.RUnlock()
	out := make([]values.Record, len(refs))
	for i, ref := range refs {
		out[i] = e.record(ref, rows[i])
	}
	return out
}

// Patch merges fields into ref's row.
func (e *engine) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	row, ok := e.rows[ref]
	if !ok {
		return values.SaveResult{}, fmt.Errorf("aitools: patch %s: not found", ref)
	}
	next := maps.Clone(row)
	maps.Copy(next, fields)
	if _, uriChanged := fields["uri"]; ref.Kind == ArtifactKind && uriChanged {
		if err := e.patchArtifactURI(ref, next); err != nil {
			return values.SaveResult{}, err
		}
	}
	e.put(ref, next)
	return values.NewSaveResult(e.record(ref, next), e.rev, slices.Sorted(maps.Keys(fields))), nil
}

// Relate links from to to; Related answers the link both ways.
func (e *engine) Relate(_ string, from, to values.Ref) (values.SaveResult, error) {
	e.mu.Lock()
	if _, ok := e.rows[from]; !ok {
		e.mu.Unlock()
		return values.SaveResult{}, fmt.Errorf("aitools: relate %s: not found", from)
	}
	if !slices.Contains(e.edges[from], to) {
		e.edges[from] = append(e.edges[from], to)
		e.rev++
	}
	e.mu.Unlock()
	return e.saved(from)
}

// Unrelate removes the link from from to to.
func (e *engine) Unrelate(_ string, from, to values.Ref) (values.SaveResult, error) {
	e.mu.Lock()
	if slices.Contains(e.edges[from], to) {
		e.edges[from] = slices.DeleteFunc(e.edges[from], func(r values.Ref) bool { return r == to })
		e.rev++
	}
	e.mu.Unlock()
	return e.saved(from)
}

// Archive sets ref's archiveStatus to archived.
func (e *engine) Archive(ref values.Ref) (values.SaveResult, error) {
	return e.Patch(ref, values.Map{"archiveStatus": "archived"})
}

// Restore clears ref's archiveStatus.
func (e *engine) Restore(ref values.Ref) (values.SaveResult, error) {
	return e.Patch(ref, values.Map{"archiveStatus": ""})
}

// saved is ref as it stands now, as a save result.
func (e *engine) saved(ref values.Ref) (values.SaveResult, error) {
	rec, err := e.Load(ref)
	return values.NewSaveResult(rec, e.Rev(), nil), err
}

// linked returns the refs explicitly related to from, either way.
func (e *engine) linked(from values.Ref) []values.Ref {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := slices.Clone(e.edges[from])
	for src, ends := range e.edges {
		if slices.Contains(ends, from) {
			out = append(out, src)
		}
	}
	return out
}

// Rev grows with every change.
func (e *engine) Rev() int64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.rev
}
