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

	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/search"
	"ofam.dev/matomeru/subsystems/values"
)

// kindFiles holds the config kinds (kinds.json) and the base layers this
// package owns (defaults/).
//
//go:embed kinds.json defaults/*.json defaults/nouns/*.json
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

// KindTable holds one kind's records: the base layer and the user's overrides,
// each keyed by record id. An override's properties lie over the base
// record's, so a user row need name only what it changes.
type KindTable struct {
	spec      kindSpec
	base      map[string]values.Map
	order     []string
	overrides map[string]values.Map
}

// Merge returns the record id holds: the override's properties over the
// base record's.
func (t *KindTable) Merge(id string) (values.Map, bool) {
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

// IDs lists every record id: base order, then the user's new ids sorted.
func (t *KindTable) IDs() []string {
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

// EnsureID copies fields and assigns a generated id if needed.
func (t *KindTable) EnsureID(fields values.Map, nextRev int64) values.Map {
	next := maps.Clone(fields)
	if next == nil {
		next = values.Map{}
	}
	if recordID(t.spec, next) == "" {
		next[t.spec.IDField] = fmt.Sprintf("%s-%d", t.Kind(), nextRev)
	}
	return next
}

// StageOverride prepares the next override map without changing the table.
// next is a private, normalized record. When its id is absent it keeps oldID.
func (t *KindTable) StageOverride(oldID string, next values.Map) (string, map[string]values.Map) {
	id := recordID(t.spec, next)
	if id == "" {
		id = oldID
		next[t.spec.IDField] = id
	}
	staged := maps.Clone(t.overrides)
	if oldID != "" && oldID != id {
		delete(staged, oldID)
	}
	staged[id] = next
	return id, staged
}

// ReplaceOverrides commits a successfully read or persisted override map.
func (t *KindTable) ReplaceOverrides(overrides map[string]values.Map) {
	t.overrides = overrides
}

// ReplaceFrom adopts staged base, order, and overrides atomically.
func (t *KindTable) ReplaceFrom(staged *KindTable) {
	t.base, t.order, t.overrides = staged.base, staged.order, staged.overrides
}

// OrderOverridesLast applies edited default records after untouched defaults
// so user overrides targeting a binding slot always win.
func (t *KindTable) OrderOverridesLast() {
	if len(t.overrides) == 0 {
		return
	}
	t.order = slices.Clone(t.order)
	slices.SortStableFunc(t.order, func(a, b string) int {
		switch {
		case t.overrides[a] == nil && t.overrides[b] != nil:
			return -1
		case t.overrides[a] != nil && t.overrides[b] == nil:
			return 1
		default:
			return 0
		}
	})
}

// engine is the live config: every config kind's records, read as
// values.Record aggregates and written back to the config directory. It
// implements values.GraphReader, values.RecordWriter, values.PageSource and
// values.SettingsReader.
type engine struct {
	mu      sync.RWMutex
	files   KindFileStore
	kinds   []string
	tables  map[string]*KindTable
	rev     int64
	changes *events.Events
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
	s := &engine{
		files:   newKindFileStore(dir),
		tables:  map[string]*KindTable{},
		changes: events.New(),
	}
	for _, spec := range specs {
		t, err := newKindTable(spec)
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

func newKindTable(spec kindSpec) (*KindTable, error) {
	t := &KindTable{spec: spec, base: map[string]values.Map{}, overrides: map[string]values.Map{}}
	for _, name := range spec.Bases {
		rows, err := baseLayer(name)
		if err != nil {
			return nil, fmt.Errorf("config: %s base %s: %w", spec.Kind, name, err)
		}
		t.Lay(rows)
	}
	return t, nil
}

// Lay merges rows into the base layer: a row's properties over the record
// of the same id, or a new record.
func (t *KindTable) Lay(rows []values.Map) {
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
func (s *engine) Dir() string { return s.files.Dir() }

// Kinds lists the config kinds in declaration order.
func (s *engine) Kinds() []string { return slices.Clone(s.kinds) }

// Owns reports whether kind is a config kind.
func (s *engine) Owns(kind string) bool {
	_, ok := s.tables[kind]
	return ok
}

const configReloaded = "config.reloaded"

// OnReload adds fn to the subscribers told of each edited record and each
// kind read again on Reload.
func (s *engine) OnReload(fn func(Change)) {
	s.changes.Subscribe(configReloaded, func(ev events.Event) {
		fn(ev.Payload["change"].(Change))
	})
}

func (s *engine) notify(changes ...Change) {
	batch := make([]events.Event, 0, len(changes))
	for _, change := range changes {
		batch = append(batch, change.event())
	}
	s.changes.Dispatch(batch...)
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
	return t.Schema(), true
}

// Kind returns the name shared by the table's records.
func (t *KindTable) Kind() string { return t.spec.Kind }

// Schema returns the table's record schema.
func (t *KindTable) Schema() values.Schema { return t.spec.Schema }

func (t *KindTable) specForFiles() kindSpec { return t.spec }

func (t *KindTable) record(m values.Map, reader values.GraphReader, writer values.RecordWriter) values.Record {
	ref := values.Ref{Kind: t.Kind(), ID: recordID(t.spec, m)}
	return values.NewRecord(ref, t.Schema(), m, reader, writer)
}

// Load returns the config record ref names.
func (s *engine) Load(ref values.Ref) (values.Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tables[ref.Kind]
	if !ok {
		return values.Record{}, fmt.Errorf("config: no config kind %q", ref.Kind)
	}
	m, ok := t.Merge(ref.ID)
	if !ok {
		return values.Record{}, fmt.Errorf("config: no %s", ref)
	}
	return t.record(m, s, s), nil
}

// all returns every record of kind in order.
func (s *engine) all(kind string) ([]values.Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tables[kind]
	if !ok {
		return nil, fmt.Errorf("config: no config kind %q", kind)
	}
	return t.records(s, s), nil
}

func (t *KindTable) records(reader values.GraphReader, writer values.RecordWriter) []values.Record {
	ids := t.IDs()
	out := make([]values.Record, 0, len(ids))
	for _, id := range ids {
		m, _ := t.Merge(id)
		out = append(out, t.record(m, reader, writer))
	}
	return out
}

// Query reads the records of spec.Kind, filtered, sorted and cut as spec
// asks: one page of them when spec.Page names one.
func (s *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	recs, err := s.all(spec.Kind)
	if err != nil {
		return values.RecordSet{}, err
	}
	return s.querySet(recs, spec), nil
}

func (s *engine) querySet(recs []values.Record, spec values.QuerySpec) values.RecordSet {
	// Config queries refine this kind's rows. Carry the supplied descriptor
	// intact for subsequent pages, including any relation hops it names.
	refinement := spec
	refinement.Hops = nil
	plan := search.NewPlan(refinement)
	set := values.NewRecordSet(recs, s).Filter(values.FilterSpec{Query: spec.Query})
	items := plan.Refine(set, false, spec.Limit).Items()
	if !plan.IsPaged() {
		return values.NewQueriedRecordSet(items, s, spec)
	}
	return values.NewPagedRecordSet(plan.CutPage(items), s, spec, plan.Page(), len(items))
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
