package config

import "ofam.dev/matomeru/subsystems/values"

// Config is the config subsystem's entry point: every config record (noun,
// page, verb, binding, route, theme, setting) read, edited and written back
// to its JSON file through the one record pipeline.
type Config struct {
	engine *engine
}

// New returns the config of dir ("" keeps every change in memory).
func New(dir string) (*Config, error) {
	e, err := newEngine(dir)
	return &Config{engine: e}, err
}

// Dir returns the config directory ("" when changes stay in memory).
func (c *Config) Dir() string { return c.engine.Dir() }

// Kinds lists the config kinds.
func (c *Config) Kinds() []string { return c.engine.Kinds() }

// Load returns the config record ref names.
func (c *Config) Load(ref values.Ref) (values.Record, error) { return c.engine.Load(ref) }

// Query reads config records of spec.Kind.
func (c *Config) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return c.engine.Query(spec)
}

// Create adds a config record of kind.
func (c *Config) Create(kind string, fields values.Map) (values.Record, error) {
	return c.engine.Create(kind, fields)
}

// OnReload adds a hook told of every config change.
func (c *Config) OnReload(fn func(Change)) { c.engine.OnReload(fn) }

// Reload reads the config directory again.
func (c *Config) Reload() error { return c.engine.Reload() }

// Pages answers page definitions from the page records.
func (c *Config) Pages() values.PageSource { return c.engine }

// Settings reads the setting records.
func (c *Config) Settings() values.SettingsReader { return c.engine }

// Over returns one reader of primary's records and the config records.
func (c *Config) Over(primary values.GraphReader) values.GraphReader {
	return newUnion(primary, c.engine)
}
