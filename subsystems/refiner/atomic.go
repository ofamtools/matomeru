package refiner

import "ofam.dev/matomeru/subsystems/values"

// Patch describes a batch write to one record.
type Patch struct {
	Ref    values.Ref
	Fields values.Map
}

// AtomicWriter applies a group of record patches in a single transaction.
// All patches become visible together, or the transaction keeps every prior value.
type AtomicWriter interface {
	values.RecordWriter
	PatchMany(action string, patches []Patch) error
}

type atomicWriter struct {
	writer    values.RecordWriter
	patchMany func(string, []Patch) error
}

// WithAtomicPatches adds a transaction function to an existing record writer.
func WithAtomicPatches(writer values.RecordWriter, patchMany func(string, []Patch) error) AtomicWriter {
	return atomicWriter{writer: writer, patchMany: patchMany}
}

func (w atomicWriter) PatchMany(action string, patches []Patch) error {
	return w.patchMany(action, patches)
}

func (w atomicWriter) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	return w.writer.Patch(ref, fields)
}

func (w atomicWriter) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	return w.writer.Relate(kind, from, to)
}

func (w atomicWriter) Unrelate(kind string, from, to values.Ref) (values.SaveResult, error) {
	return w.writer.Unrelate(kind, from, to)
}

func (w atomicWriter) Archive(ref values.Ref) (values.SaveResult, error) {
	return w.writer.Archive(ref)
}

func (w atomicWriter) Restore(ref values.Ref) (values.SaveResult, error) {
	return w.writer.Restore(ref)
}
