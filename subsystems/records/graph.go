package records

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// defaultHierarchy is the noun hierarchy every Engine starts with: data,
// one line per noun, declared on the child only.
//
//go:embed hierarchy.json
var defaultHierarchy []byte

var _ values.LineageReader = (*engine)(nil)

// parentField is the field of a created record that names its immediate
// parent whatever the parent's kind.
const parentField = "parent"

// hierarchy is the live table of each noun's place in the graph. Every copy
// of an engine (As, In, Named) shares one, so an edit is seen by all.
type hierarchy struct {
	mu    sync.RWMutex
	specs map[string]values.HierarchySpec
}

// newHierarchy returns the table hierarchy.json declares.
func newHierarchy() *hierarchy {
	h := &hierarchy{specs: map[string]values.HierarchySpec{}}
	var specs []values.HierarchySpec
	if err := json.Unmarshal(defaultHierarchy, &specs); err != nil {
		return h
	}
	for _, spec := range specs {
		h.specs[spec.Kind] = spec.Clone()
	}
	return h
}

// spec returns kind's place; a kind the table does not name has no parent
// and no refs.
func (h *hierarchy) spec(kind string) values.HierarchySpec {
	h.mu.RLock()
	defer h.mu.RUnlock()
	spec := h.specs[kind].Clone()
	spec.Kind = kind
	return spec
}

// put stores spec as its kind's place.
func (h *hierarchy) put(spec values.HierarchySpec) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.specs[spec.Kind] = spec.Clone()
}

// all returns a copy of the whole table.
func (h *hierarchy) all() map[string]values.HierarchySpec {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[string]values.HierarchySpec, len(h.specs))
	for kind, spec := range h.specs {
		out[kind] = spec.Clone()
	}
	return out
}

// In returns a copy of the Engine working inside scope: a record it creates
// is linked to the scope's active record of each kind its noun declares as
// its parent or as a ref.
func (e *engine) In(scope values.Scope) *engine {
	next := *e
	next.scope = scope
	return &next
}

// Scope returns the ambient scope the Engine works in.
func (e *engine) Scope() values.Scope { return e.scope }

// Named returns a copy of the Engine whose database is known by key.
func (e *engine) Named(key string) *engine {
	next := *e
	next.dbKey = key
	if key == "" {
		next.dbKey = values.DefaultKey
	}
	return &next
}

// DB returns the key the Engine's database is known by.
func (e *engine) DB() string { return e.dbKey }

// Hierarchy returns every noun's place in the graph, by kind.
func (e *engine) Hierarchy() map[string]values.HierarchySpec { return e.graph.all() }

// SetHierarchy declares kind's immediate parent kind and the refs it
// originates, keeping its shortcut paths. Records created from then on are
// linked by it; records that exist keep the links they were created with.
func (e *engine) SetHierarchy(kind, parent string, refs []string) {
	spec := e.graph.spec(kind)
	spec.Parent, spec.Refs = parent, slices.Clone(refs)
	e.graph.put(spec)
}

// SetPath names a shortcut on kind: Singular(name) walks hops (no hops
// removes the shortcut).
func (e *engine) SetPath(kind, name string, hops []string) {
	e.graph.put(e.graph.spec(kind).WithPath(name, hops))
}

// QueryProvenance answers spec like Query and returns the rows with their
// provenance: the database, the spec, the store revision, and when and how
// long the query ran.
func (e *engine) QueryProvenance(spec values.QuerySpec) (values.QueryResult, error) {
	return values.ExecuteQuery(e, e.dbKey, spec)
}

// depthMeta is the key of a belongsTo edge's meta that holds the depth the
// reference was inherited at.
const depthMeta = "depth"

// directLink is one link a new record sets itself: the edge and its end.
type directLink struct {
	edge string
	to   values.Ref
}

// linkCreated links a record just created into the graph. First the links
// it sets itself (directLinks), each a direct edge. Then the ones it
// inherits from its parent and from sources, the other value objects it was
// made from (inheritSingularLinks).
func (e *engine) linkCreated(child values.Ref, fields values.Map, sources []values.Record) error {
	spec := e.graph.spec(child.Kind)
	var direct []values.Ref
	for _, link := range e.directLinks(spec, fields, sources) {
		if err := e.insertEdge(child, link.edge, link.to, nil); err != nil {
			return err
		}
		direct = append(direct, link.to)
	}
	if parent, ok := e.suppliedParent(spec, fields); ok {
		sources = append([]values.Record{e.source(parent)}, sources...)
	}
	return e.inheritSingularLinks(child, direct, sources)
}

// directLinks lists the links a new record of spec's kind sets itself: a
// ref edge to each kind its noun declares in Refs, its parent edge, and a
// source edge to each of sources. The parent and the declared refs come
// from the fields it was created with, else from the ambient scope.
func (e *engine) directLinks(spec values.HierarchySpec, fields values.Map, sources []values.Record) []directLink {
	var out []directLink
	for _, kind := range spec.Refs {
		if target, ok := e.suppliedLink(spec.Kind, kind, kind, fields); ok {
			out = append(out, directLink{edge: values.EdgeRef, to: target})
		}
	}
	if parent, ok := e.suppliedParent(spec, fields); ok {
		out = append(out, directLink{edge: values.EdgeParent, to: parent})
	}
	for _, source := range sources {
		out = append(out, directLink{edge: values.EdgeSource, to: source.Ref()})
	}
	return out
}

// source returns ref as a live value object to inherit from; an end that
// is no stored record still has the outgoing relations the store holds.
func (e *engine) source(ref values.Ref) values.Record {
	if rec, err := e.Load(ref); err == nil {
		return rec
	}
	schema, _ := e.Schema(ref.Kind)
	return values.NewRecord(ref, schema, nil, e, e)
}

// Outgoing returns the end of every relation that starts at ref: a
// belongsTo edge at the depth it was inherited at, any other at depth 0.
func (e *engine) Outgoing(ref values.Ref) ([]values.LineageItem, error) {
	rels, err := e.store.Related(coreRef(ref), "", data.Outgoing)
	if err != nil {
		return nil, fmt.Errorf("records: outgoing %s: %w", ref, err)
	}
	out := make([]values.LineageItem, len(rels))
	for i, rel := range rels {
		out[i] = values.NewLineageItem(valueRef(rel.To), edgeDepth(rel))
	}
	return out, nil
}

// edgeDepth is the depth rel's end was set at: what a belongsTo edge's meta
// says (1 when it says nothing), 0 for an edge the record set itself.
func edgeDepth(rel data.Relation) int {
	if rel.Kind != values.EdgeBelongsTo {
		return 0
	}
	return values.Args(rel.Meta).Int(depthMeta, 1)
}

// suppliedParent returns the immediate parent a new record of spec's kind
// was given: its "parent" field, else the field or the scope's record of
// the parent kind its noun declares.
func (e *engine) suppliedParent(spec values.HierarchySpec, fields values.Map) (values.Ref, bool) {
	if parent, ok := e.fieldLink(spec.Kind, parentField, "", fields); ok {
		return parent, true
	}
	if spec.Parent == "" {
		return values.Ref{}, false
	}
	return e.suppliedLink(spec.Kind, spec.Parent, spec.Parent, fields)
}

// suppliedLink returns the record of wantKind a new record of kind was
// given: named by field among its fields, else the scope's.
func (e *engine) suppliedLink(kind, field, wantKind string, fields values.Map) (values.Ref, bool) {
	if ref, ok := e.fieldLink(kind, field, wantKind, fields); ok {
		return ref, true
	}
	return e.scope.Ref(wantKind)
}

// fieldLink reads fields[field] as a reference to a record of wantKind (""
// is any kind). A Ref or a Record is always one; "kind:id" text is one
// unless kind's noun declares field as something other than a reference
// (a turn's prompt text is text).
func (e *engine) fieldLink(kind, field, wantKind string, fields values.Map) (values.Ref, bool) {
	if _, text := fields[field].(string); text && e.declaresNonRef(kind, field) {
		return values.Ref{}, false
	}
	ref, ok := values.Args(fields).Ref(field)
	if !ok || (wantKind != "" && ref.Kind != wantKind) {
		return values.Ref{}, false
	}
	return ref, true
}

// declaresNonRef reports whether kind's noun declares field with a type
// other than reference.
func (e *engine) declaresNonRef(kind, field string) bool {
	schema, _ := e.store.Registry().Get(kind)
	for _, f := range schema.Fields {
		if f.Name == field {
			return f.Type != core.ParamRef
		}
	}
	return false
}

// inheritSingularLinks stamps on child a direct belongsTo edge to every
// reference it inherits from sources, by values.MergeLineage's one rule:
// per kind the closest depth wins, and distinct references tied at that
// depth (a turn touching 2 tasks) are skipped, never guessed. direct, the
// links child set itself, are the closest there is. Each edge records the
// depth it was inherited at, so the child's own children weigh it the same
// way. Nothing is ever rewritten afterwards: what a record was created
// under is what it stays linked to.
func (e *engine) inheritSingularLinks(child values.Ref, direct []values.Ref, sources []values.Record) error {
	lineages := make([][]values.LineageItem, len(sources))
	for i, source := range sources {
		lineages[i] = source.TrackedLineage()
	}
	for _, item := range values.MergeLineage(child.Kind, direct, lineages...) {
		if item.Depth() == 0 {
			continue // a direct link: already written
		}
		if err := e.insertEdge(child, values.EdgeBelongsTo, item.Ref(), map[string]any{depthMeta: item.Depth()}); err != nil {
			return err
		}
	}
	return nil
}

// insertEdge writes the relation from -kind-> to.
func (e *engine) insertEdge(from values.Ref, kind string, to values.Ref, meta map[string]any) error {
	_, _, err := e.store.Relate(data.RelateInput{From: coreRef(from), Kind: kind, To: coreRef(to), Meta: meta}, e.actor)
	return err
}

// DefaultHierarchy returns hierarchy.json: the noun hierarchy every records
// instance starts with, one row per noun.
func DefaultHierarchy() []byte { return slices.Clone(defaultHierarchy) }
