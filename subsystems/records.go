// Package subsystems holds the high-level facades of Matomeru's subsystems.
package subsystems

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/values"
)

// RecordsFacade is the records subsystem's whole high-level surface: Load,
// Query and Create. Everything else lives on the Record and RecordSet they
// return.
type RecordsFacade struct {
	engine *records.Engine
}

// NewRecords returns the records facade over store.
func NewRecords(store *data.Store) *RecordsFacade {
	return &RecordsFacade{engine: records.New(store)}
}

// Load returns the live record ref names.
func (r *RecordsFacade) Load(ref values.Ref) (values.Record, error) { return r.engine.Load(ref) }

// Query returns the live records spec selects.
func (r *RecordsFacade) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return r.engine.Query(spec)
}

// Create stores a new record of kind and returns it live.
func (r *RecordsFacade) Create(kind string, fields values.Map) (values.Record, error) {
	return r.engine.Create(kind, fields)
}

// Reader returns the graph reader other subsystems resolve records with.
func (r *RecordsFacade) Reader() values.GraphReader { return r.engine }
