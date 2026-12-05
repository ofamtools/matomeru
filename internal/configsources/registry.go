// Package configsources holds the record writers of nouns whose records are
// served from the user's config files (harnesses.json, agent_profiles.json,
// prompt_segments.json), registered by record source name, so the app, the
// daemon and the CLI write the same files the same way: one field at a time,
// atomically, with a dated backup (configfile.Save).
package configsources

import (
	"sync"
	"time"

	"ofam.dev/matomeru/data"
)

// Registry maps record source names (a noun file's recordSource) to writers.
type Registry struct {
	mu      sync.RWMutex
	writers map[string]data.RecordWriter
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{writers: map[string]data.RecordWriter{}} }

// Register makes w the writer of the records source name serves.
func (r *Registry) Register(name string, w data.RecordWriter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.writers[name] = w
}

// Lookup returns the writer registered under name, or nil.
func (r *Registry) Lookup(name string) data.RecordWriter {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if w, ok := r.writers[name]; ok {
		return w
	}
	return nil
}

// Standard returns the writers of every config-file source over the config
// directory dir: the harness file, each collection of Collections(dir) and
// the node writer (node records write rules of the active tweak).
func Standard(dir string, now func() time.Time) *Registry {
	r := NewRegistry()
	if dir == "" {
		return r
	}
	r.Register(HarnessSourceName, Harness{Path: HarnessPath(dir), Now: now})
	for _, c := range Collections(dir, now) {
		r.Register(c.Name, c)
	}
	r.Register(ViewSourceName, NewNodeWriter(dir, now))
	return r
}

// WithSettingDefaults gives the writers that read a setting from
// settings.json the bundled defaults (the caller's settings catalog), used
// when the user's file does not set it. It returns r.
func (r *Registry) WithSettingDefaults(defaults func(name string) any) *Registry {
	if w, ok := r.Lookup(ViewSourceName).(NodeWriter); ok {
		w.Defaults = defaults
		r.Register(ViewSourceName, w)
	}
	return r
}

// Install registers Standard(dir) and the noun records' writer over the
// store's registry (Nouns: schemas.json) as store's writers, so its writes
// of a served kind change that kind's file. It returns the registry.
func Install(store *data.Store, dir string) *Registry {
	r := Standard(dir, time.Now)
	if dir != "" {
		r.Register(NounsSourceName, NewNouns(dir, store.Registry()))
	}
	store.SetRecordWriters(r.Lookup)
	return r
}
