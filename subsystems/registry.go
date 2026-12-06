package subsystems

import (
	"fmt"

	"ofam.dev/matomeru/subsystems/registry"
	"ofam.dev/matomeru/subsystems/values"
)

// RegistryFacade is the registry subsystem's high-level surface: register
// noun kinds, make and track their instances, and list or page through them.
type RegistryFacade struct {
	engine *registry.Engine
}

// NewRegistry returns an empty registry facade.
func NewRegistry() *RegistryFacade { return &RegistryFacade{engine: registry.New()} }

// Register sets the builder for kind.
func (r *RegistryFacade) Register(kind string, build registry.Builder) {
	r.engine.Register(kind, build)
}

// RegisterSource sets the lazy external source for kind.
func (r *RegistryFacade) RegisterSource(kind string, src registry.Source) {
	r.engine.RegisterSource(kind, src)
}

// Make builds an instance of kind from props and tracks it.
func (r *RegistryFacade) Make(kind string, props values.Map) (values.Instance, error) {
	return r.engine.Make(kind, props)
}

// Track puts inst in the live slot of its Ref, replacing any earlier snapshot.
func (r *RegistryFacade) Track(inst values.Instance) { r.engine.Track(inst) }

// Release drops the live instance ref names.
func (r *RegistryFacade) Release(ref values.Ref) bool { return r.engine.Release(ref) }

// Get returns the live instance ref names.
func (r *RegistryFacade) Get(ref values.Ref) (values.Instance, bool) { return r.engine.Get(ref) }

// Kinds lists every known kind, sorted.
func (r *RegistryFacade) Kinds() []string { return r.engine.Kinds() }

// ActiveKinds lists the kinds with at least one instance, sorted.
func (r *RegistryFacade) ActiveKinds() []string { return r.engine.ActiveKinds() }

// Counts returns the instance count of every known kind.
func (r *RegistryFacade) Counts() []values.KindCount { return r.engine.Counts() }

// AllForKind returns every instance of kind.
func (r *RegistryFacade) AllForKind(kind string) ([]values.Instance, error) {
	return r.engine.AllForKind(kind)
}

// PageForKind returns page 1 of kind's instances.
func (r *RegistryFacade) PageForKind(kind string, pageSize int) (values.PagedSet, error) {
	return r.engine.PageForKind(kind, pageSize)
}

// MakeAs makes an instance of kind and returns it as T.
func MakeAs[T values.Instance](r *RegistryFacade, kind string, props values.Map) (T, error) {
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
