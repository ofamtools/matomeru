package records

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/values"
)

// Records is the records subsystem's entry point: Load, Query and Create.
// Everything else lives on the Record and RecordSet they return.
type Records struct {
	engine *engine
}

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

// Reader returns the graph reader other subsystems resolve records with.
func (r *Records) Reader() values.GraphReader { return r.engine }
