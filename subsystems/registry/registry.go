// Package registry is the noun-instance registry: it knows every noun kind,
// builds instances of them, tracks the live ones by Ref, and pages through
// them (live in memory, or lazily from an external source).
package registry

import (
	"fmt"

	"ofam.dev/matomeru/subsystems/values"
)

// Registry is the registry subsystem's entry point: register noun kinds,
// make and track their instances, and list or page through them.
type Registry struct {
	engine *engine
}

// New returns an empty registry.
func New() *Registry { return &Registry{engine: newEngine()} }

// Register sets the builder for kind.
func (r *Registry) Register(kind string, build Builder) { r.engine.Register(kind, build) }

// RegisterSource sets the lazy external source for kind.
func (r *Registry) RegisterSource(kind string, src Source) { r.engine.RegisterSource(kind, src) }

// Make builds an instance of kind from props and tracks it.
func (r *Registry) Make(kind string, props values.Map) (values.Instance, error) {
	return r.engine.Make(kind, props)
}

// Track puts inst in the live slot of its Ref, replacing any earlier snapshot.
func (r *Registry) Track(inst values.Instance) { r.engine.Track(inst) }

// Release drops the live instance ref names.
func (r *Registry) Release(ref values.Ref) bool { return r.engine.Release(ref) }

// Get returns the live instance ref names.
func (r *Registry) Get(ref values.Ref) (values.Instance, bool) { return r.engine.Get(ref) }

// Kinds lists every known kind, sorted.
func (r *Registry) Kinds() []string { return r.engine.Kinds() }

// ActiveKinds lists the kinds with at least one instance, sorted.
func (r *Registry) ActiveKinds() []string { return r.engine.ActiveKinds() }

// Counts returns the instance count of every known kind.
func (r *Registry) Counts() []values.KindCount { return r.engine.Counts() }

// AllForKind returns every instance of kind.
func (r *Registry) AllForKind(kind string) ([]values.Instance, error) {
	return r.engine.AllForKind(kind)
}

// PageForKind returns page 1 of kind's instances.
func (r *Registry) PageForKind(kind string, pageSize int) (values.PagedSet, error) {
	return r.engine.PageForKind(kind, pageSize)
}

// MakeAs makes an instance of kind and returns it as T.
func MakeAs[T values.Instance](r *Registry, kind string, props values.Map) (T, error) {
	inst, err := r.Make(kind, props)
	typed, ok := inst.(T)
	return typed, makeAsError[T](kind, inst, ok, err)
}

// makeAsError is Make's error, or the type mismatch MakeAs found.
func makeAsError[T values.Instance](kind string, inst values.Instance, ok bool, err error) error {
	if err != nil || ok {
		return err
	}
	var want T
	return fmt.Errorf("registry: make %q: built %T, not %T", kind, inst, want)
}
