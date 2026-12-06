package config

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named Config instances of this process. The
// DefaultKey one, unless registered, is the built-in config in memory.
var instances = values.NewNamed[Config]("config", builtin)

// builtin is the built-in config with no directory, which a test proves loads.
func builtin() *Config {
	c, err := New("")
	if err != nil {
		panic("subsystems/config: " + err.Error())
	}
	return c
}

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Config, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *Config) { instances.Register(key, inst) }

// Load is Config.Load on the DefaultKey instance.
func Load(ref values.Ref) (values.Record, error) { return instances.MustDefault().Load(ref) }

// Query is Config.Query on the DefaultKey instance.
func Query(spec values.QuerySpec) (values.RecordSet, error) {
	return instances.MustDefault().Query(spec)
}

// Create is Config.Create on the DefaultKey instance.
func Create(kind string, fields values.Map) (values.Record, error) {
	return instances.MustDefault().Create(kind, fields)
}

// Reload is Config.Reload on the DefaultKey instance.
func Reload() error { return instances.MustDefault().Reload() }
