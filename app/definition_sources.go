package app

import (
	"context"
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The registries the app runs on (its nouns and their fields, verbs,
// bindings, modes, settings and routes) are served as the records of the
// nouns that describe them. A noun file names its registry with
// "recordSource": "registry:<name>"; each registry has one projection to
// definitions, and everything else (snapshot, revision, provenance fields,
// shadows for star, archive, notes and tags) is this one source.

// definitionSourcePrefix starts the record source name of a registry.
const definitionSourcePrefix = "registry:"

// The kinds a definition's references point at, as their noun files name
// them.
const (
	kindNoun    = "noun"
	kindVerb    = "verb"
	kindBinding = "binding"
	kindMode    = "mode"
	kindTrait   = "trait"
	kindRoute   = "route"
)

// Where built-in definitions are read from: the embedded data files, and the
// Go packages that still define instances in code (debt under law 3).
const (
	appPackage          = "ofam.dev/matomeru/app"
	defaultBindingsDir  = "app/bindings"
	modesFile           = "app/modes.json"
	defaultSettingsDir  = "defaults/settings"
	ochazukeCorePackage = "ofam.dev/ochazuke/core"
)

// definition is one thing a registry defines, as a record of the noun that
// describes it. Fields are named as that noun file names them; a single
// reference is a {kind, id} value (refValue). Source and DefinedIn are its
// D3 provenance: where it comes from (builtin, extension:<id>, user-config,
// store) and the file that declares it.
//
// Relations are the relations the definition is an end of that its registry
// derives (a noun declares a field): the source serves them on both ends
// (RelationSource), never stores them.
type definition struct {
	ID        string
	Fields    map[string]any
	Source    string
	DefinedIn string
	Relations []data.Relation
}

// record is the definition as a record of kind, its provenance in the
// noun file's source and definedIn fields.
func (d definition) record(kind string) data.Record {
	fields := make(map[string]any, len(d.Fields)+2)
	maps.Copy(fields, d.Fields)
	fields["source"], fields["definedIn"] = d.Source, d.DefinedIn
	return data.Record{Kind: kind, ID: d.ID, Fields: fields}
}

// definitionSource serves one registry's definitions. stamp reads what
// identifies the registry's current state: the values its writers replace
// when it changes and their lengths (identityOf), never the contents. When
// the stamp differs from the snapshot's, list projects the registry again.
// Both run on the UI goroutine (Revision is called there), so Records, which
// runs in the background, reads only the snapshot.
type definitionSource struct {
	app   *App
	list  func(*App) []definition
	stamp func(*App) []any

	listing atomic.Bool // list is running (Revision holds mu): a count of this source's own kind cannot read the snapshot

	mu   sync.Mutex
	seen []any
	rev  int64
	snap []definition
	rels map[core.Ref][]data.Relation // the snapshot's relations, by each end
}

// registerDefinitionSource registers the record source "registry:<name>"
// over one of the app's registries.
func (a *App) registerDefinitionSource(name string, list func(*App) []definition, stamp func(*App) []any) {
	a.RegisterRecordSource(definitionSourcePrefix+name, &definitionSource{app: a, list: list, stamp: stamp})
}

// Revision lists the registry again when its stamp moved, and returns the
// revision of the snapshot.
func (s *definitionSource) Revision(string) int64 {
	stamp := s.stamp(s.app)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rev == 0 || !slices.Equal(stamp, s.seen) {
		s.listing.Store(true)
		s.snap, s.seen = plainDefinitions(s.list(s.app)), stamp
		s.listing.Store(false)
		s.rels = relationIndex(s.snap)
		s.rev++
	}
	return s.rev
}

// count is how many definitions the source serves, after listing them again
// when its stamp moved. ok is false while the source is being listed (the
// list asking for its own count): the caller knows the list's length then.
func (s *definitionSource) count(kind string) (n int, ok bool) {
	if s.listing.Load() {
		return 0, false
	}
	s.Revision(kind)
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.snap), true
}

// Records returns the last snapshot as records of kind.
func (s *definitionSource) Records(_ context.Context, kind string) ([]data.Record, error) {
	s.mu.Lock()
	defs := s.snap
	s.mu.Unlock()
	out := make([]data.Record, 0, len(defs))
	for _, d := range defs {
		out = append(out, d.record(kind))
	}
	return out, nil
}

// Relations returns the relations of the last snapshot with ref at either
// end.
func (s *definitionSource) Relations(ref core.Ref) []data.Relation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.rels[ref])
}

// relationIndex indexes the definitions' relations by each end.
func relationIndex(defs []definition) map[core.Ref][]data.Relation {
	out := map[core.Ref][]data.Relation{}
	for _, d := range defs {
		for _, rel := range d.Relations {
			out[rel.From] = append(out[rel.From], rel)
			if rel.To != rel.From {
				out[rel.To] = append(out[rel.To], rel)
			}
		}
	}
	return out
}

// servedRelation is the relation from -kind-> to a definition source serves,
// with an ID that names it, so the same relation keeps its ID.
func servedRelation(from core.Ref, kind string, to core.Ref, position int) data.Relation {
	return data.Relation{ID: "served:" + data.RefText(from) + ":" + kind + ":" + data.RefText(to), From: from, Kind: kind, To: to, Position: position}
}

// plainDefinitions turns every field into the plain JSON value the store
// keeps (maps, lists, strings, numbers, bools), so a shadow can copy it and
// the snapshot shares nothing with the app's registries. Empty values are
// left out.
func plainDefinitions(defs []definition) []definition {
	for i := range defs {
		defs[i].Fields = plainFields(defs[i].Fields)
	}
	return defs
}

func plainFields(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if p := plainValue(v); p != nil && p != "" {
			out[k] = p
		}
	}
	return out
}

// plainValue is v as a plain JSON value: scalars as they are, maps and lists
// copied value by value, anything else (structs, typed lists) through JSON.
// A nil map or list is no value.
func plainValue(v any) any {
	switch x := v.(type) {
	case nil, string, bool, int, int64, float64:
		return x
	case []string:
		return stringList(x)
	case map[string]any:
		return plainMap(x)
	case []any:
		return plainList(x)
	}
	var out any
	if b, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func plainMap(m map[string]any) any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, e := range m {
		out[k] = plainValue(e)
	}
	return out
}

func plainList(values []any) any {
	if values == nil {
		return nil
	}
	out := make([]any, len(values))
	for i, e := range values {
		out[i] = plainValue(e)
	}
	return out
}

func stringList(values []string) any {
	if values == nil {
		return nil
	}
	out := make([]any, len(values))
	for i, s := range values {
		out[i] = s
	}
	return out
}

// refValue is a single reference to id of kind; no id is no reference.
func refValue(kind, id string) any {
	if id == "" {
		return nil
	}
	return map[string]any{"kind": kind, "id": id}
}

// sliceIdentity tells one slice value from another without reading its
// elements: a writer that replaces or grows the slice changes it. Holding it
// keeps the old array alive, so its address cannot be reused by a new one.
type sliceIdentity[T any] struct {
	first *T
	n     int
}

func identityOf[T any](s []T) any {
	id := sliceIdentity[T]{n: len(s)}
	if cap(s) > 0 {
		id.first = &s[:1][0]
	}
	return id
}

// configPath is name in the configuration directory (just name when the app
// runs without one).
func (a *App) configPath(name string) string {
	if a.opts.ConfigDir == "" {
		return name
	}
	return filepath.Join(a.opts.ConfigDir, name)
}

// extensionID names an extension by its binary, as its provenance says it.
func extensionID(binary string) string { return filepath.Base(binary) }

// registerDefinitionSources registers the record source of every registry
// a meta-noun file names.
func (a *App) registerDefinitionSources() {
	a.registerSchemaDefinitions()
	a.registerKeymapDefinitions()
	a.registerConfigDefinitions()
	a.registerRegisterDefinitions()
	a.registerScopeDefinitions()
	a.registerViewDefinitions()
	a.registerUIConceptDefinitions()
}
