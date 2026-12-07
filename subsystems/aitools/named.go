package aitools

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named AITools instances of this process. The
// DefaultKey instance, unless registered, takes every default Option.
var instances = values.NewNamed[AITools]("aitools", func() *AITools { return New(Options{}) })

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*AITools, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *AITools) { instances.Register(key, inst) }

// Discover is AITools.Discover on the DefaultKey instance.
func Discover() (values.RecordSet, error) { return instances.MustDefault().Discover() }

// Prepare is AITools.Prepare on the DefaultKey instance.
func Prepare(spec RunSpec) (values.Record, error) { return instances.MustDefault().Prepare(spec) }

// Invoke is AITools.Invoke on the DefaultKey instance.
func Invoke(spec RunSpec) (values.Record, error) { return instances.MustDefault().Invoke(spec) }

// RecordArtifact is AITools.RecordArtifact on the DefaultKey instance.
func RecordArtifact(runID, uri, title string) (values.Record, error) {
	return instances.MustDefault().RecordArtifact(runID, uri, title)
}

// OpenersFor is AITools.OpenersFor on the DefaultKey instance.
func OpenersFor(uri string) []OpenerSpec { return instances.MustDefault().OpenersFor(uri) }

// Open is AITools.Open on the DefaultKey instance.
func Open(ref values.Ref, openerID string) (OpenerSpec, error) {
	return instances.MustDefault().Open(ref, openerID)
}

// Reader is AITools.Reader on the DefaultKey instance.
func Reader() values.GraphReader { return instances.MustDefault().Reader() }
