// Package records is the records subsystem: it wraps the real data.Store
// and hands out live values.Record and values.RecordSet aggregates wired to
// a reader (graph traversal) and a writer (mutations).
package records

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext/sqlite"
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// DefaultActor is the actor of writes made through Records built by New.
var DefaultActor = core.Actor{Kind: "system", ID: "records", Label: "records subsystem"}

// engine implements values.GraphReader and values.RecordWriter over one
// data.Store.
type engine struct {
	store *sqlite.Store
	actor core.Actor
	dbKey string
	scope values.Scope
	graph *hierarchy
}

var (
	_ values.GraphReader   = (*engine)(nil)
	_ values.RecordWriter  = (*engine)(nil)
	_ values.RecordCreator = (*engine)(nil)
)

func openStore(dsn string) (*sqlite.Store, error) { return sqlite.Open(dsn) }

// newEngine returns an engine over store, writing as DefaultActor.
func newEngine(store *sqlite.Store) *engine {
	return &engine{store: store, actor: DefaultActor, dbKey: values.DefaultKey, graph: newHierarchy()}
}

// As returns a copy of the engine whose writes are recorded under actor.
func (e *engine) As(actor core.Actor) *engine {
	next := *e
	next.actor = actor
	return &next
}

// Load returns the record ref names as it is now.
func (e *engine) Load(ref values.Ref) (values.Record, error) {
	rec, err := e.store.GetCurrent(coreRef(ref))
	if err != nil {
		return values.Record{}, fmt.Errorf("records: load %s: %w", ref, err)
	}
	return e.projector().record(*rec), nil
}

// Create stores a new record of kind and returns it live, linked into the
// implicit noun graph (see linkCreated).
func (e *engine) Create(kind string, fields values.Map) (values.Record, error) {
	return e.CreateFrom(kind, fields)
}

// CreateFrom is Create for a record made from other value objects: it is
// linked to each source, and beside its parent's it inherits each source's
// flat outgoing lineage (values.MergeLineage).
func (e *engine) CreateFrom(kind string, fields values.Map, sources ...values.Record) (values.Record, error) {
	rec, _, err := e.store.Create(data.CreateInput{Kind: kind, Fields: e.storedFields(kind, fields)}, e.actor)
	if err != nil {
		return values.Record{}, fmt.Errorf("records: create %s: %w", kind, err)
	}
	if err := e.linkCreated(valueRef(rec.Ref()), fields, sources); err != nil {
		return values.Record{}, fmt.Errorf("records: link %s: %w", data.RefText(rec.Ref()), err)
	}
	return e.projector().record(*rec), nil
}

// Schema returns kind's complete field contract: the noun's own fields and
// the universal properties every record has.
func (e *engine) Schema(kind string) (values.Schema, bool) {
	return e.projector().schemaOf(kind)
}

// Rev returns the store revision: the number of its latest change set.
func (e *engine) Rev() int64 {
	n, err := e.store.LatestChangeSetNumber()
	if err != nil {
		return e.store.LastWrittenRev()
	}
	return n
}

// Patch writes fields to ref through the store's one property pipeline.
func (e *engine) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	return e.mutate(ref, nil, func() (*data.Record, error) {
		rec, _, err := e.store.Patch(data.PatchInput{Ref: coreRef(ref), Fields: e.storedFields(ref.Kind, fields)}, e.actor)
		return rec, err
	})
}

// Relate adds the relation from -kind-> to.
func (e *engine) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	var changed []string
	return e.mutate(from, &changed, func() (*data.Record, error) {
		_, cs, err := e.store.Relate(data.RelateInput{From: coreRef(from), Kind: kind, To: coreRef(to)}, e.actor)
		if cs != nil {
			changed = append(changed, kind)
		}
		return nil, err
	})
}

// Unrelate removes the relation from -kind-> to.
func (e *engine) Unrelate(kind string, from, to values.Ref) (values.SaveResult, error) {
	var changed []string
	return e.mutate(from, &changed, func() (*data.Record, error) {
		cs, err := e.store.Unrelate(coreRef(from), kind, coreRef(to), e.actor)
		if cs != nil {
			changed = append(changed, kind)
		}
		return nil, err
	})
}

// Archive archives ref.
func (e *engine) Archive(ref values.Ref) (values.SaveResult, error) {
	return e.mutate(ref, nil, func() (*data.Record, error) {
		rec, _, err := e.store.Archive(coreRef(ref), e.actor)
		return rec, err
	})
}

// Restore restores ref from the archive.
func (e *engine) Restore(ref values.Ref) (values.SaveResult, error) {
	return e.mutate(ref, nil, func() (*data.Record, error) {
		rec, _, err := e.store.Restore(coreRef(ref), e.actor)
		return rec, err
	})
}

// mutate runs one write on ref and answers the updated record, the store
// revision after it, and every property whose value the write changed
// (found by comparing the record before and after) followed by extra: what
// the write changed outside the record's own properties (a relation kind).
// write may return the record under its new identity, or nil to have it
// read again.
func (e *engine) mutate(ref values.Ref, extra *[]string, write func() (*data.Record, error)) (values.SaveResult, error) {
	before, err := e.Load(ref)
	if err != nil {
		return values.SaveResult{}, err
	}
	rec, err := write()
	if err != nil {
		return values.SaveResult{}, fmt.Errorf("records: write %s: %w", ref, err)
	}
	if rec == nil {
		if rec, err = e.store.GetCurrent(coreRef(ref)); err != nil {
			return values.SaveResult{}, fmt.Errorf("records: reload %s: %w", ref, err)
		}
	}
	after := e.projector().record(*rec)
	changed := changedFields(before.Raw(), after.Raw())
	if extra != nil {
		changed = append(changed, *extra...)
	}
	return values.NewSaveResult(after, e.Rev(), changed), nil
}

// changedFields names, sorted, every key whose value differs between the
// two property maps.
func changedFields(before, after values.Map) []string {
	var out []string
	for k, v := range after {
		if old, ok := before[k]; !ok || !reflect.DeepEqual(old, v) {
			out = append(out, k)
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// storedFields turns written values into the store's forms: a values.Ref
// becomes a core.Ref, and "kind:id" text written to a reference field of
// kind's schema becomes that reference.
func (e *engine) storedFields(kind string, fields values.Map) map[string]any {
	schema, _ := e.store.Registry().Get(kind)
	refFields := schema.RefFieldNames()
	out := make(map[string]any, len(fields))
	for name, v := range fields {
		out[name] = storedValue(v, slices.Contains(refFields, name))
	}
	return out
}

func storedValue(v any, refField bool) any {
	switch x := v.(type) {
	case values.Ref:
		return coreRef(x)
	case *values.Ref:
		if x == nil {
			return nil
		}
		return coreRef(*x)
	case []values.Ref:
		out := make([]any, len(x))
		for i, ref := range x {
			out[i] = coreRef(ref)
		}
		return out
	case string:
		if ref, ok := values.ParseRef(x); ok && refField {
			return coreRef(ref)
		}
	}
	return v
}

func coreRef(ref values.Ref) core.Ref { return core.Ref{Kind: ref.Kind, ID: ref.ID} }

func valueRef(ref core.Ref) values.Ref { return values.Ref{Kind: ref.Kind, ID: ref.ID} }

// notFound reports an error that only says a record is not there.
func notFound(err error) bool { return errors.Is(err, data.ErrNotFound) }

func (e *engine) patchMany(patches []values.PropertyPatch) error {
	inputs := make([]data.PatchInput, 0, len(patches))
	for _, patch := range patches {
		ref := patch.Ref()
		inputs = append(inputs, data.PatchInput{Ref: coreRef(ref), Fields: e.storedFields(ref.Kind, patch.Fields())})
	}
	_, err := e.store.PatchMany(inputs, "", "", e.actor)
	return err
}
