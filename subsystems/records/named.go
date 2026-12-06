package records

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/values"
)

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named Records instances of this process.
var instances = values.NewNamed[Records]("records", nil)

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Records, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register builds Records over store and puts it under key (DefaultKey when
// key is empty), replacing any earlier instance.
func Register(key string, store *data.Store) *Records { return instances.Register(key, New(store)) }

// Load is Records.Load on the DefaultKey instance.
func Load(ref values.Ref) (values.Record, error) {
	r, err := instances.Default()
	if err != nil {
		return values.Record{}, err
	}
	return r.Load(ref)
}

// Query is Records.Query on the DefaultKey instance.
func Query(spec values.QuerySpec) (values.RecordSet, error) {
	r, err := instances.Default()
	if err != nil {
		return values.RecordSet{}, err
	}
	return r.Query(spec)
}

// Create is Records.Create on the DefaultKey instance.
func Create(kind string, fields values.Map) (values.Record, error) {
	r, err := instances.Default()
	if err != nil {
		return values.Record{}, err
	}
	return r.Create(kind, fields)
}

// Reader is Records.Reader on the DefaultKey instance.
func Reader() (values.GraphReader, error) {
	r, err := instances.Default()
	if err != nil {
		return nil, err
	}
	return r.Reader(), nil
}
