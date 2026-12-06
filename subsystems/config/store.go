// Package config is the clean-room config subsystem: one Config holding
// every config record — nouns, pages, verbs, bindings, routes, themes and
// settings — as ordinary records of one schema and record pipeline. Each kind
// is a base layer of built-in data overlaid by the user's JSON files in a
// config directory; editing any record through Record.Set writes its file
// atomically and tells every OnReload hook, so a running app reflects it.
package config

import (
	"embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"sync"

	"ofam.dev/matomeru/subsystems/values"
)

// kindFiles holds the config kinds (kinds.json) and the base layers this
// package owns (defaults/).
//
//go:embed kinds.json defaults/*.json
var kindFiles embed.FS

// kindSpec declares one config kind: its schema, the record property that
// is its id, where its user file lives (one file of every record, or one
// file per record in a directory) and the base layers under it, merged
// property by property in order.
type kindSpec struct {
	Kind    string        `json:"kind"`
	File    string        `json:"file,omitempty"`
	Dir     string        `json:"dir,omitempty"`
	IDField string        `json:"idField"`
	Bases   []string      `json:"bases"`
	Schema  values.Schema `json:"schema"`
}

// table is one kind's records: the base layer and the user's overrides,
// each keyed by record id. An override's properties lie over the base
// record's, so a user row need name only what it changes.
type table struct {
	spec      kindSpec
	base      map[string]values.Map
	order     []string
	overrides map[string]values.Map
}

// merged returns the record id holds: the override's properties over the
// base record's.
func (t *table) merged(id string) (values.Map, bool) {
	base, inBase := t.base[id]
	over, inOver := t.overrides[id]
	if !inOver {
		return base, inBase
	}
	if !inBase {
		return over, true
	}
	m := maps.Clone(base)
	maps.Copy(m, over)
	return m, true
}

// ids lists every record id: base order, then the user's new ids sorted.
func (t *table) ids() []string {
	out := slices.Clone(t.order)
	var added []string
	for id := range t.overrides {
		if _, ok := t.base[id]; !ok {
			added = append(added, id)
		}
	}
	sort.Strings(added)
	return append(out, added...)
}

// engine is the live config: every config kind's records, read as
// values.Record aggregates and written back to the config directory. It
// implements values.GraphReader, values.RecordWriter, values.PageSource and
// values.SettingsReader.
type engine struct {
	mu     sync.RWMutex
	dir    string
	kinds  []string
	tables map[string]*table
	rev    int64
	hooks  []func(Change)
}

var (
	_ values.GraphReader    = (*engine)(nil)
	_ values.RecordWriter   = (*engine)(nil)
	_ values.PageSource     = (*engine)(nil)
	_ values.SettingsReader = (*engine)(nil)
)

// newEngine returns the engine of the built-in config overlaid by the user's
// files in dir. An empty dir keeps every change in memory.
func newEngine(dir string) (*engine, error) {
	var specs []kindSpec
	b, err := kindFiles.ReadFile("kinds.json")
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if err := json.Unmarshal(b, &specs); err != nil {
		return nil, fmt.Errorf("config: kinds.json: %w", err)
	}
	s := &engine{dir: dir, tables: map[string]*table{}}
	for _, spec := range specs {
		t, err := newTable(spec)
		if err != nil {
			return nil, err
		}
		s.kinds = append(s.kinds, spec.Kind)
		s.tables[spec.Kind] = t
	}
	if err := s.readAll(); err != nil {
		return nil, err
	}
	return s, nil
}

func newTable(spec kindSpec) (*table, error) {
	t := &table{spec: spec, base: map[string]values.Map{}, overrides: map[string]values.Map{}}
	for _, name := range spec.Bases {
		rows, err := baseLayer(name)
		if err != nil {
			return nil, fmt.Errorf("config: %s base %s: %w", spec.Kind, name, err)
		}
		t.lay(rows)
	}
	return t, nil
}

// lay merges rows into the base layer: a row's properties over the record
// of the same id, or a new record.
func (t *table) lay(rows []values.Map) {
	for _, row := range rows {
		id := recordID(t.spec, row)
		if id == "" {
			continue
		}
		cur, seen := t.base[id]
		if !seen {
			t.order = append(t.order, id)
			cur = values.Map{}
		}
		maps.Copy(cur, row)
		t.base[id] = cur
	}
}

// recordID is the id property of m, or "" when it has none.
func recordID(spec kindSpec, m values.Map) string {
	s, _ := m[spec.IDField].(string)
	return s
}

// Dir returns the config directory ("" when changes stay in memory).
func (s *engine) Dir() string { return s.dir }

// Kinds lists the config kinds in declaration order.
func (s *engine) Kinds() []string { return slices.Clone(s.kinds) }

// Owns reports whether kind is a config kind.
func (s *engine) Owns(kind string) bool {
	_, ok := s.tables[kind]
	return ok
}

// OnReload adds fn to the hooks told of every change: one Change per edited
// record, and one per kind on Reload.
func (s *engine) OnReload(fn func(Change)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks = append(s.hooks, fn)
}

func (s *engine) notify(changes ...Change) {
	s.mu.RLock()
	hooks := slices.Clone(s.hooks)
	s.mu.RUnlock()
	for _, c := range changes {
		for _, fn := range hooks {
			fn(c)
		}
	}
}

// Reload reads the config directory again and tells every hook, one Change
// per kind.
func (s *engine) Reload() error {
	s.mu.Lock()
	err := s.readAll()
	s.rev++
	s.mu.Unlock()
	if err != nil {
		return err
	}
	changes := make([]Change, 0, len(s.kinds))
	for _, kind := range s.kinds {
		changes = append(changes, Change{kind: kind, reload: true})
	}
	s.notify(changes...)
	return nil
}

// Rev returns the store revision: it grows by one with every change.
func (s *engine) Rev() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rev
}

// Schema returns the schema of config kind.
func (s *engine) Schema(kind string) (values.Schema, bool) {
	t, ok := s.tables[kind]
	if !ok {
		return values.Schema{}, false
	}
	return t.spec.Schema, true
}

func (s *engine) record(t *table, m values.Map) values.Record {
	ref := values.Ref{Kind: t.spec.Kind, ID: recordID(t.spec, m)}
	return values.NewRecord(ref, t.spec.Schema, m, s, s)
}

// Load returns the config record ref names.
func (s *engine) Load(ref values.Ref) (values.Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tables[ref.Kind]
	if !ok {
		return values.Record{}, fmt.Errorf("config: no config kind %q", ref.Kind)
	}
	m, ok := t.merged(ref.ID)
	if !ok {
		return values.Record{}, fmt.Errorf("config: no %s", ref)
	}
	return s.record(t, m), nil
}

// all returns every record of kind in order.
func (s *engine) all(kind string) ([]values.Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tables[kind]
	if !ok {
		return nil, fmt.Errorf("config: no config kind %q", kind)
	}
	out := make([]values.Record, 0, len(t.base)+len(t.overrides))
	for _, id := range t.ids() {
		m, _ := t.merged(id)
		out = append(out, s.record(t, m))
	}
	return out, nil
}

// Query reads the records of spec.Kind, filtered, sorted and cut as spec
// asks: one page of them when spec.Page names one.
func (s *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	recs, err := s.all(spec.Kind)
	if err != nil {
		return values.RecordSet{}, err
	}
	set := values.NewRecordSet(recs, s).Filter(values.Filter{Query: spec.Query})
	for _, field := range slices.Sorted(maps.Keys(spec.Where)) {
		set = set.Where(field, spec.Where[field])
	}
	if spec.SortBy != "" {
		set = set.SortBy(spec.SortBy, spec.Desc)
	}
	items := set.Limit(spec.Limit).Items()
	if spec.Page == nil {
		return values.NewQueriedRecordSet(items, s, spec), nil
	}
	page := *spec.Page
	start := min(page.Offset(), len(items))
	end := min(start+page.MaxSize(), len(items))
	return values.NewPagedRecordSet(items[start:end], s, spec, page, len(items)), nil
}

// Related returns the records of targetKind that from names in a property,
// or that name from in one of theirs.
func (s *engine) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	src, err := s.Load(from)
	if err != nil {
		return nil, err
	}
	candidates, err := s.all(targetKind)
	if err != nil {
		return nil, err
	}
	var out []values.Record
	for _, rec := range candidates {
		if rec.Ref() == from {
			continue
		}
		if names(src.Raw(), rec.Ref()) || names(rec.Raw(), from) {
			out = append(out, rec)
		}
	}
	return out, nil
}

// names reports whether a property of raw holds ref (as "kind:id" or id).
func names(raw values.Map, ref values.Ref) bool {
	for _, v := range raw {
		for _, s := range stringValues(v) {
			if s == ref.ID || s == ref.String() {
				return true
			}
		}
	}
	return false
}

// stringValues returns v's string values: v itself, or a list's strings.
func stringValues(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
