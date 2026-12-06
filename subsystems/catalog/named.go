package catalog

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named Catalog instances of this process.
var instances = values.NewNamed[Catalog]("catalog", New)

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Catalog, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *Catalog) { instances.Register(key, inst) }

// ForNoun is Catalog.ForNoun on the DefaultKey instance.
func ForNoun(kind string) values.NounProfile { return instances.MustDefault().ForNoun(kind) }

// Open is Catalog.Open on the DefaultKey instance.
func Open() values.Catalog { return instances.MustDefault().Open() }

// Reader is Catalog.Reader on the DefaultKey instance.
func Reader() values.CatalogReader { return instances.MustDefault().Reader() }
