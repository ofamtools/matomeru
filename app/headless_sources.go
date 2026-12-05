package app

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext"
	"ofam.dev/ochazuke/core"
)

// ServeSources makes store answer the nouns a record source serves (the
// registries the meta-nouns list, harnesses.json, the config-file
// collections, the change sets, the action log) where no TUI runs over it:
// the CLI, `mtm mcp serve` and the daemon. It installs a data.ExternalReader
// that, the first time a served kind is asked for, builds the app over store
// with the configuration of configDir (New), so every source is registered
// the one way the TUI registers it (registerRecordSources), and from then on
// reads the source each time it is asked, laying the store's shadows over
// what it serves. A store no served kind is asked of never builds the app.
// The TUI's New installs its own reader over this one.
func ServeSources(store *data.Store, configDir string) {
	if store == nil {
		return
	}
	store.SetExternalReader(&headlessSources{store: store, configDir: configDir})
}

// headlessSources is the reader ServeSources installs. Reads are serialized:
// a source's Revision and Records run one after another, as on the UI
// goroutine.
type headlessSources struct {
	store     *data.Store
	configDir string

	building atomic.Bool // New is running; asks meanwhile go to the store
	mu       sync.Mutex
	app      *App
	built    bool
}

// ExternalRecords reads kind from the source its schema names, each record
// with its shadow laid over it, and keeps what keep accepts. false when no
// registered source serves kind (the store answers then).
func (h *headlessSources) ExternalRecords(kind string, keep func(data.Record) bool) ([]data.Record, bool) {
	if !h.sourced(kind) || h.building.Load() {
		return nil, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.appLocked()
	if a == nil {
		return nil, false
	}
	_, src := a.recordSourceFor(kind)
	if src == nil {
		return nil, false
	}
	src.Revision(kind) // a registry's source takes its snapshot here
	raw, err := src.Records(context.Background(), kind)
	if err != nil {
		return nil, false
	}
	out := make([]data.Record, 0, len(raw))
	for _, rec := range raw {
		if keep == nil || keep(rec) {
			out = append(out, ext.Overlay(h.store, rec))
		}
	}
	return out, true
}

// ExternalRaw reads one record of kind from its source as the source serves
// it: no shadow laid over it and no store read (data.ExternalRawReader).
func (h *headlessSources) ExternalRaw(kind, id string) (data.Record, bool) {
	if !h.sourced(kind) || h.building.Load() {
		return data.Record{}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.built && h.store.WriteOpen() {
		return data.Record{}, false // building the app reads the store, which waits for the open write
	}
	a := h.appLocked()
	if a == nil {
		return data.Record{}, false
	}
	_, src := a.recordSourceFor(kind)
	if src == nil {
		return data.Record{}, false
	}
	src.Revision(kind)
	raw, err := src.Records(context.Background(), kind)
	if err != nil {
		return data.Record{}, false
	}
	for _, rec := range raw {
		if rec.ID == id {
			return rec, true
		}
	}
	return data.Record{}, false
}

// ExternalRelations returns the relations the app's relation sources serve
// on ref, when a source serves ref's kind (data.ExternalRelationReader).
func (h *headlessSources) ExternalRelations(ref core.Ref) []data.Relation {
	if !h.sourced(ref.Kind) || h.building.Load() {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.appLocked()
	if a == nil {
		return nil
	}
	return a.servedRelations(ref)
}

// sourced reports whether kind's schema names a record source other than
// the store.
func (h *headlessSources) sourced(kind string) bool {
	if kind == "" {
		return false
	}
	sc, ok := h.store.Registry().Get(kind)
	if !ok {
		return false
	}
	name := strings.TrimSpace(sc.RecordSource)
	return name != "" && name != data.RecordSourceStore
}

// appLocked builds the app once. New installs the app's own reader on the
// store (RegisterRecordSource), which serves only what a running UI loop
// has read, so this reader is installed again after it.
func (h *headlessSources) appLocked() *App {
	if h.built {
		return h.app
	}
	h.built = true
	h.building.Store(true)
	a, err := New(h.store, Options{ConfigDir: h.configDir})
	h.building.Store(false)
	h.store.SetExternalReader(h)
	if err != nil {
		return nil
	}
	h.app = a
	return a
}
