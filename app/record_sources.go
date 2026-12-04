package app

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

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

// RelationSource is a RecordSource that also serves relations between its
// records and others: ones it derives from what it serves (a noun declares
// and uses its fields), never stored. The store lays them beside the stored
// relations of a ref whose kind a source serves (data.ExternalRelationReader).
type RelationSource interface {
	// Relations returns every relation the source serves with ref at either
	// end, from its last snapshot. It is called from any goroutine.
	Relations(ref core.Ref) []data.Relation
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
// the source and reads its nouns again (a failed read too). The first
// registration installs the store's ExternalReader (sourceReader).
func (a *App) RegisterRecordSource(name string, src RecordSource) {
	name = strings.TrimSpace(name)
	if name == "" || src == nil {
		return
	}
	if a.ext.recordSources == nil {
		a.ext.recordSources = map[string]RecordSource{}
	}
	a.ext.recordSources[name] = src
	rs, _ := src.(RelationSource)
	a.sourceReader().register(name, rs)
	for _, kind := range a.ext.readCache.Keys() {
		if n, _ := a.recordSourceFor(kind); n == name {
			a.ext.readCache.MarkStale(kind)
		}
	}
	for kind := range a.ext.sourceRevs {
		if n, _ := a.recordSourceFor(kind); n == name {
			delete(a.ext.sourceRevs, kind) // read again, a failed read too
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
	a.sourceReader().bind(kind, source)
	a.ext.readCache.MarkStale(kind)
	delete(a.ext.sourceRevs, kind)
}

// recordSourceFor returns the name and source serving kind: the one bound
// to it at mount time, else the registered source its schema names. A
// schema naming a source nobody registered is read from the store.
func (a *App) recordSourceFor(kind string) (string, RecordSource) {
	if kind == "" {
		return "", nil
	}
	var reg *data.Registry
	if a.Store != nil {
		reg = a.Store.Registry()
	}
	name := sourceNameFor(kind, a.ext.kindSources, reg)
	if name == "" {
		return "", nil
	}
	src := a.ext.recordSources[name]
	if src == nil {
		return "", nil
	}
	return name, src
}

// sourceNameFor is the name of the source serving kind: the one bound to it
// at mount time, else the one its schema names ("" for neither).
func sourceNameFor(kind string, bound map[string]string, reg *data.Registry) string {
	if name := bound[kind]; name != "" {
		return name
	}
	if sc, ok := reg.Get(kind); ok {
		return strings.TrimSpace(sc.RecordSource)
	}
	return ""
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
// store's shadows laid over them, starting a background read when one is
// due (readSourced). Archived records are left out unless the global
// archived toggle is on.
func (a *App) externalRecords(kind string) ([]data.Record, bool) {
	items, ok := a.externalRecordsAll(kind)
	if !ok || a.nav.showArchived {
		return items, ok
	}
	out := items[:0:0]
	for _, rec := range items {
		if !rec.IsArchived() {
			out = append(out, rec)
		}
	}
	return out, true
}

// externalRecordsAll is externalRecords with the archived records kept,
// whatever the global archived toggle says: what a count of the noun's
// active and archived records reads.
func (a *App) externalRecordsAll(kind string) ([]data.Record, bool) {
	_, src := a.recordSourceFor(kind)
	if src == nil {
		return nil, false
	}
	snap := a.readSourced(kind, src)
	items := make([]data.Record, 0, len(snap.Items))
	for _, raw := range snap.Items {
		items = append(items, ext.Overlay(a.Store, raw))
	}
	return items, true
}

// sourcedRevision moves each time a sourced noun's records are read again,
// so chrome titled by a sourced record (a Show tab) draws its current title.
func (a *App) sourcedRevision() uint64 {
	if a.ext.readCache == nil {
		return 0
	}
	return a.ext.readCache.Revision()
}

// readSourced returns kind's snapshot and starts a background read of it
// when one is due: kind was never read, its snapshot is marked stale, or its
// source's revision moved since the last read. A read that failed is tried
// again only then, so a failing source is not asked on every frame.
func (a *App) readSourced(kind string, src RecordSource) data.Snapshot {
	if a.ext.readCache == nil {
		a.ext.readCache = data.NewReadCache()
	}
	snap, ok := a.ext.readCache.Get(kind)
	rev := src.Revision(kind)
	readRev, read := a.ext.sourceRevs[kind]
	if !read || rev != readRev || (ok && snap.Stale) {
		a.fetchExternal(kind, src, rev)
	}
	return snap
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
			if a.ext.sourceRevs == nil {
				a.ext.sourceRevs = map[string]int64{}
			}
			a.ext.sourceRevs[kind] = rev
			if err != nil {
				a.fail("query "+kind, err)
				return s
			}
			cache.Put(kind, items, len(items))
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

// sourceReader is the store's data.ExternalReader: a Show page, a reference
// chip or a back-reference section reads a sourced noun from the ReadCache
// its list draws from, with each kept record's shadow laid over it
// (ext.Overlay). It is safe from any goroutine: it keeps its own copy of the
// registered and bound source names, and it notes each served kind it is
// asked about for the UI goroutine to read when due (checkSourceReads), as
// a list reads its own kind.
type sourceReader struct {
	cache *data.ReadCache
	store *data.Store

	mu        sync.Mutex
	names     map[string]bool           // registered source names
	relations map[string]RelationSource // registered sources that serve relations, by name
	bound     map[string]string         // kind → source bound to it at mount time
	asked     map[string]bool           // served kinds asked about since the last check
}

// sourceReader returns the app's reader, installing it on the store first.
func (a *App) sourceReader() *sourceReader {
	if a.ext.readCache == nil {
		a.ext.readCache = data.NewReadCache()
	}
	if a.ext.reader == nil {
		a.ext.reader = &sourceReader{cache: a.ext.readCache, store: a.Store,
			names: map[string]bool{}, relations: map[string]RelationSource{}, bound: map[string]string{}, asked: map[string]bool{}}
		if a.Store != nil {
			a.Store.SetExternalReader(a.ext.reader)
		}
	}
	return a.ext.reader
}

func (r *sourceReader) register(name string, rs RelationSource) {
	r.mu.Lock()
	r.names[name] = true
	if rs != nil {
		r.relations[name] = rs
	} else {
		delete(r.relations, name)
	}
	r.mu.Unlock()
}

func (r *sourceReader) bind(kind, name string) {
	r.mu.Lock()
	r.bound[kind] = name
	r.mu.Unlock()
}

// serves reports whether a registered source serves kind, noting it as
// asked about when one does.
func (r *sourceReader) serves(kind string) bool {
	var reg *data.Registry
	if r.store != nil {
		reg = r.store.Registry()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.names[sourceNameFor(kind, r.bound, reg)] {
		return false
	}
	r.asked[kind] = true
	return true
}

// ExternalRecords returns the cached records of a served kind that keep
// accepts, each with its shadow laid over it; false when no source serves
// kind or it has not been read yet.
func (r *sourceReader) ExternalRecords(kind string, keep func(data.Record) bool) ([]data.Record, bool) {
	if !r.serves(kind) {
		return nil, false
	}
	snap, ok := r.cache.Get(kind)
	if !ok {
		return nil, false
	}
	out := make([]data.Record, 0, len(snap.Items))
	for _, raw := range snap.Items {
		if keep == nil || keep(raw) {
			out = append(out, ext.Overlay(r.store, raw))
		}
	}
	return out, true
}

// ExternalRaw returns one cached record of a served kind as its source
// served it, with no shadow laid over it and no store read: what a write
// needs to make the record's shadow (data.ExternalRawReader).
func (r *sourceReader) ExternalRaw(kind, id string) (data.Record, bool) {
	if !r.serves(kind) {
		return data.Record{}, false
	}
	snap, ok := r.cache.Get(kind)
	if !ok {
		return data.Record{}, false
	}
	for _, raw := range snap.Items {
		if raw.ID == id {
			return raw, true
		}
	}
	return data.Record{}, false
}

// ExternalRelations returns the relations the registered relation sources
// serve on ref, when a source serves ref's kind. It notes every kind those
// sources serve as asked about, so their snapshots are read when due and a
// Show page fills on a later draw.
func (r *sourceReader) ExternalRelations(ref core.Ref) []data.Relation {
	if !r.serves(ref.Kind) {
		return nil
	}
	var reg *data.Registry
	if r.store != nil {
		reg = r.store.Registry()
	}
	r.mu.Lock()
	names := slices.Sorted(maps.Keys(r.relations))
	sources := maps.Clone(r.relations)
	if reg != nil {
		for _, sc := range reg.List() {
			if sources[sourceNameFor(sc.Kind, r.bound, reg)] != nil {
				r.asked[sc.Kind] = true
			}
		}
	}
	r.mu.Unlock()
	var out []data.Relation
	for _, name := range names {
		out = append(out, sources[name].Relations(ref)...)
	}
	return out
}

// servedRelations is ExternalRelations read where no UI loop runs: each
// relation source's kinds take their snapshot first (Revision), as
// ExternalRecords does for a served kind.
func (a *App) servedRelations(ref core.Ref) []data.Relation {
	names := slices.Sorted(maps.Keys(a.ext.recordSources))
	var out []data.Relation
	for _, name := range names {
		rs, ok := a.ext.recordSources[name].(RelationSource)
		if !ok {
			continue
		}
		for _, sc := range a.Store.Registry().List() {
			if n, _ := a.recordSourceFor(sc.Kind); n == name {
				a.ext.recordSources[name].Revision(sc.Kind)
			}
		}
		out = append(out, rs.Relations(ref)...)
	}
	return out
}

// takeAsked returns the kinds asked about since the last call, sorted, and
// forgets them.
func (r *sourceReader) takeAsked() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	kinds := make([]string, 0, len(r.asked))
	for kind := range r.asked {
		kinds = append(kinds, kind)
	}
	clear(r.asked)
	slices.Sort(kinds)
	return kinds
}

// checkSourceReads reads again, in the background, each served kind the
// store's reader was asked about since the last check whose read is due
// (readSourced), so a Show page or a reference section fills on its first
// draw and follows its source after an edit made outside the app. It runs on
// the UI goroutine after each build of the view.
func (a *App) checkSourceReads() {
	if a.ext.reader == nil {
		return
	}
	for _, kind := range a.ext.reader.takeAsked() {
		if _, src := a.recordSourceFor(kind); src != nil {
			a.readSourced(kind, src)
		}
	}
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
