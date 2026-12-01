package app

import (
	"context"
	"os"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext"
	"ofam.dev/ochazuke/core"
)

// RecordSource serves the records of a noun whose things live outside mtm's
// store: a mounted extension's catalog, a config file (harnesses.json), a log.
// A noun file names its source with "recordSource"; the source is an I/O
// adapter registered in Go by name (RegisterRecordSource). Lists, trees,
// pickers, counts, Show pages, star, archive and notes work on sourced
// records as on stored ones: the app reads them through a ReadCache that
// refreshes in the background and lays the store's shadow record of the same
// kind and ID over each one (ext.Overlay), so nothing is written to the source.
type RecordSource interface {
	// Records lists every record of kind. It runs on a background goroutine.
	Records(ctx context.Context, kind string) ([]data.Record, error)
	// Revision changes whenever the records of kind change. The app lists
	// again when it differs from the revision its snapshot was read at. A
	// source that cannot tell returns a constant; it is listed again when
	// marked stale (a verb naming the kind in exec.refreshKinds).
	Revision(kind string) int64
}

// RecordSourceFuncs makes a RecordSource of two functions. A nil Rev is a
// source that cannot tell when its records change.
type RecordSourceFuncs struct {
	List func(ctx context.Context, kind string) ([]data.Record, error)
	Rev  func(kind string) int64
}

// Records calls List.
func (f RecordSourceFuncs) Records(ctx context.Context, kind string) ([]data.Record, error) {
	if f.List == nil {
		return nil, nil
	}
	return f.List(ctx, kind)
}

// Revision calls Rev.
func (f RecordSourceFuncs) Revision(kind string) int64 {
	if f.Rev == nil {
		return 0
	}
	return f.Rev(kind)
}

// extSourcePrefix starts the source name of a mounted extension binary.
const extSourcePrefix = "ext:"

// extRecordSource is a mounted extension: `BINARY query` lists its records.
type extRecordSource struct {
	binary string
	store  *data.Store
}

func (s extRecordSource) Records(ctx context.Context, kind string) ([]data.Record, error) {
	res, err := ext.QueryExternal(ctx, s.binary, kind, s.store)
	return res.Items, err
}

func (extRecordSource) Revision(string) int64 { return 0 }

// RegisterRecordSource registers src under name. Every noun whose schema
// names it in recordSource is then read from it; registering again replaces
// the source and marks its nouns stale.
func (a *App) RegisterRecordSource(name string, src RecordSource) {
	name = strings.TrimSpace(name)
	if name == "" || src == nil {
		return
	}
	if a.ext.recordSources == nil {
		a.ext.recordSources = map[string]RecordSource{}
	}
	a.ext.recordSources[name] = src
	if a.ext.readCache == nil {
		a.ext.readCache = data.NewReadCache()
	}
	for _, kind := range a.ext.readCache.Keys() {
		if n, _ := a.recordSourceFor(kind); n == name {
			a.ext.readCache.MarkStale(kind)
		}
	}
	a.viewMemo.gen++
}

// bindKindSource makes source serve kind whatever kind's schema says (a
// mounted extension's nouns are served by the extension).
func (a *App) bindKindSource(kind, source string) {
	if a.ext.kindSources == nil {
		a.ext.kindSources = map[string]string{}
	}
	a.ext.kindSources[kind] = source
	if a.ext.readCache == nil {
		a.ext.readCache = data.NewReadCache()
	}
	a.ext.readCache.MarkStale(kind)
}

// recordSourceFor returns the name and source serving kind: the one bound
// to it at mount time, else the registered source its schema names. A
// schema naming a source nobody registered is read from the store.
func (a *App) recordSourceFor(kind string) (string, RecordSource) {
	if kind == "" {
		return "", nil
	}
	name := a.ext.kindSources[kind]
	if name == "" && a.Store != nil {
		if sc, ok := a.Store.Registry().Get(kind); ok {
			name = strings.TrimSpace(sc.RecordSource)
		}
	}
	if name == "" {
		return "", nil
	}
	src := a.ext.recordSources[name]
	if src == nil {
		return "", nil
	}
	return name, src
}

// recordSourceLabel is the badge a sourced noun carries in pickers and the
// Features page: "ext" for a mounted extension, else the source's name.
func (a *App) recordSourceLabel(kind string) string {
	name, _ := a.recordSourceFor(kind)
	if strings.HasPrefix(name, extSourcePrefix) {
		return "ext"
	}
	return name
}

// extCatalogBinaries maps each noun a mounted extension serves to its binary.
func (a *App) extCatalogBinaries() map[string]string {
	out := map[string]string{}
	for kind, name := range a.ext.kindSources {
		if bin, ok := strings.CutPrefix(name, extSourcePrefix); ok {
			out[kind] = bin
		}
	}
	return out
}

// isExternalKind reports whether kind's records are served by a record
// source rather than the store.
func (a *App) isExternalKind(kind string) bool {
	_, src := a.recordSourceFor(kind)
	return src != nil
}

// externalRecords returns the cached records of a sourced noun with the
// store's shadows laid over them, starting a background refresh when there
// is no snapshot, the snapshot is stale, or the source's revision moved.
func (a *App) externalRecords(kind string) ([]data.Record, bool) {
	_, src := a.recordSourceFor(kind)
	if src == nil {
		return nil, false
	}
	if a.ext.readCache == nil {
		a.ext.readCache = data.NewReadCache()
	}
	snap, ok := a.ext.readCache.Get(kind)
	rev := src.Revision(kind)
	if !ok || snap.Stale || rev != a.ext.sourceRevs[kind] {
		a.fetchExternal(kind, src, rev)
	}
	items := make([]data.Record, 0, len(snap.Items))
	for _, raw := range snap.Items {
		rec := ext.Overlay(a.Store, raw)
		if !a.nav.showArchived && rec.IsArchived() {
			continue
		}
		items = append(items, rec)
	}
	return items, true
}

func (a *App) fetchExternal(kind string, src RecordSource, rev int64) {
	if a.ext.extFetching == nil {
		a.ext.extFetching = map[string]bool{}
	}
	if a.ext.extFetching[kind] {
		return
	}
	a.ext.extFetching[kind] = true
	cache := a.ext.readCache
	a.background(func(ctx context.Context) func(core.State) core.State {
		items, err := src.Records(ctx, kind)
		return func(s core.State) core.State {
			delete(a.ext.extFetching, kind)
			if err != nil {
				a.fail("query "+kind, err)
				return s
			}
			cache.Put(kind, items, len(items))
			if a.ext.sourceRevs == nil {
				a.ext.sourceRevs = map[string]int64{}
			}
			a.ext.sourceRevs[kind] = rev
			a.viewMemo.gen++
			return s
		}
	})
}

// refreshSourcedKinds lists kinds again from their sources (after a verb
// that changed them ran); kinds no source serves are left out.
func refreshSourcedKinds(ctx context.Context, sources map[string]RecordSource) map[string]*data.QueryResult {
	out := map[string]*data.QueryResult{}
	for kind, src := range sources {
		if items, err := src.Records(ctx, kind); err == nil {
			out[kind] = &data.QueryResult{Items: items, Total: len(items)}
		}
	}
	return out
}

// sourcesOf resolves the source of each kind on the UI goroutine, so a
// background refresh reads no app maps.
func (a *App) sourcesOf(kinds []string) map[string]RecordSource {
	out := map[string]RecordSource{}
	for _, kind := range kinds {
		if _, src := a.recordSourceFor(kind); src != nil {
			out[kind] = src
		}
	}
	return out
}

// mountBuiltinCatalogs mounts the bundled catalogs (ext.BundledManifests)
// as an extension's catalog is mounted, with {{binary}} standing for the
// running mtm: the verbs of mtm's own record sources are mtm CLI commands.
// They mount before the user's actions.json, so a user action with the same
// id replaces one.
func (a *App) mountBuiltinCatalogs() {
	self, err := os.Executable()
	if err != nil || self == "" {
		self = "mtm"
	}
	manifests, errs := ext.BundledManifests()
	for _, err := range errs {
		a.warn("%v", err)
	}
	for _, m := range manifests {
		a.mountCatalogVerbs(self, m)
	}
}
