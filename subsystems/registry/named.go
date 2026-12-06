package registry

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named Registry instances of this process.
var instances = values.NewNamed[Registry]("registry", New)

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Registry, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *Registry) { instances.Register(key, inst) }

// RegisterBuilder is Registry.Register on the DefaultKey instance.
func RegisterBuilder(kind string, build Builder) { instances.MustDefault().Register(kind, build) }

// RegisterSource is Registry.RegisterSource on the DefaultKey instance.
func RegisterSource(kind string, src Source) { instances.MustDefault().RegisterSource(kind, src) }

// Make is Registry.Make on the DefaultKey instance.
func Make(kind string, props values.Map) (values.Instance, error) {
	return instances.MustDefault().Make(kind, props)
}

// Track is Registry.Track on the DefaultKey instance.
func Track(inst values.Instance) { instances.MustDefault().Track(inst) }

// Release is Registry.Release on the DefaultKey instance.
func Release(ref values.Ref) bool { return instances.MustDefault().Release(ref) }

// GetInstance is Registry.Get on the DefaultKey instance.
func GetInstance(ref values.Ref) (values.Instance, bool) { return instances.MustDefault().Get(ref) }

// Kinds is Registry.Kinds on the DefaultKey instance.
func Kinds() []string { return instances.MustDefault().Kinds() }

// ActiveKinds is Registry.ActiveKinds on the DefaultKey instance.
func ActiveKinds() []string { return instances.MustDefault().ActiveKinds() }

// Counts is Registry.Counts on the DefaultKey instance.
func Counts() []values.KindCount { return instances.MustDefault().Counts() }

// AllForKind is Registry.AllForKind on the DefaultKey instance.
func AllForKind(kind string) ([]values.Instance, error) {
	return instances.MustDefault().AllForKind(kind)
}

// PageForKind is Registry.PageForKind on the DefaultKey instance.
func PageForKind(kind string, pageSize int) (values.PagedSet, error) {
	return instances.MustDefault().PageForKind(kind, pageSize)
}
