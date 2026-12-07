package records

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/values"
)

// Records is the records subsystem's entry point: Load, Query, Execute and
// Create, the ambient scope they run in, and the noun hierarchy Create
// links by. Everything else lives on the Record, RecordSet and QueryResult
// they return.
type Records struct {
	engine *engine
}

// OpenStore opens a database for records and its configured sources.
func OpenStore(dsn string) (*data.Store, error) { return openStore(dsn) }

// New returns the records subsystem over store, writing as DefaultActor.
func New(store *data.Store) *Records { return &Records{engine: newEngine(store)} }

// Load returns the live record ref names.
func (r *Records) Load(ref values.Ref) (values.Record, error) { return r.engine.Load(ref) }

// Query returns the live records spec selects.
func (r *Records) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return r.engine.Query(spec)
}

// Create stores a new record of kind and returns it live.
func (r *Records) Create(kind string, fields values.Map) (values.Record, error) {
	return r.engine.Create(kind, fields)
}

// CreateFrom stores a new record of kind made from sources: it is linked to
// each, and inherits their flat outgoing lineage (values.MergeLineage).
func (r *Records) CreateFrom(kind string, fields values.Map, sources ...values.Record) (values.Record, error) {
	return r.engine.CreateFrom(kind, fields, sources...)
}

// Execute runs spec and returns its rows with their provenance: database,
// spec, revision, time and duration.
func (r *Records) Execute(spec values.QuerySpec) (values.QueryResult, error) {
	return r.engine.QueryProvenance(spec)
}

// DB returns the key the instance's database is known by: the key it was
// registered under.
func (r *Records) DB() string { return r.engine.DB() }

// In returns the instance working inside scope: what it creates is linked
// to the scope's active records.
func (r *Records) In(scope values.Scope) *Records { return &Records{engine: r.engine.In(scope)} }

// Scope returns the ambient scope the instance works in.
func (r *Records) Scope() values.Scope { return r.engine.Scope() }

// Hierarchy returns every noun's place in the graph, by kind.
func (r *Records) Hierarchy() map[string]values.HierarchySpec { return r.engine.Hierarchy() }

// SetHierarchy declares kind's immediate parent kind and the refs it
// originates; records created from then on are linked by it.
func (r *Records) SetHierarchy(kind, parent string, refs []string) {
	r.engine.SetHierarchy(kind, parent, refs)
}

// SetPath names a shortcut on kind: Singular(name) walks hops.
func (r *Records) SetPath(kind, name string, hops []string) { r.engine.SetPath(kind, name, hops) }

// named returns the instance with its database known by key.
func (r *Records) named(key string) *Records { return &Records{engine: r.engine.Named(key)} }

// PatchMany applies all property edits in one transaction and change set.
func (r *Records) PatchMany(patches []values.PropertyPatch) error {
	return r.engine.patchMany(patches)
}

// Reader returns the graph reader other subsystems resolve records with.
func (r *Records) Reader() values.GraphReader { return r.engine }

// Creator returns the handle other subsystems create records through.
func (r *Records) Creator() values.RecordCreator { return r.engine }

// Writer returns the mutation handle other subsystems use for records.
func (r *Records) Writer() values.RecordWriter { return r.engine }
