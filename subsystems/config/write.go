package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

// Change is one change a engine tells its OnReload hooks of: a record
// edited (Before and After) or a kind read again from disk (Reload).
type Change struct {
	kind   string
	before values.Record
	after  values.Record
	reload bool
}

// Kind returns the config kind that changed.
func (c Change) Kind() string { return c.kind }

// Before returns the record as it was; false for a new record or a reload.
func (c Change) Before() (values.Record, bool) { return c.before, !c.before.Ref().IsZero() }

// After returns the record as it is now; false for a reload.
func (c Change) After() (values.Record, bool) { return c.after, !c.after.Ref().IsZero() }

// IsReload reports whether the whole kind was read again from disk.
func (c Change) IsReload() bool { return c.reload }

// normalize gives m the form it has once written and read back as JSON, so
// a record in memory is the record on disk.
func normalize(m values.Map) (values.Map, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var out values.Map
	return out, json.Unmarshal(b, &out)
}

// Patch sets fields on the record ref names, writes its kind's file and
// tells every hook. Setting the id property moves the record to that id.
func (s *engine) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	t, ok := s.tables[ref.Kind]
	if !ok {
		return values.SaveResult{}, fmt.Errorf("config: no config kind %q", ref.Kind)
	}
	s.mu.Lock()
	cur, ok := t.merged(ref.ID)
	if !ok {
		s.mu.Unlock()
		return values.SaveResult{}, fmt.Errorf("config: no %s", ref)
	}
	before := s.record(t, cur)
	next := maps.Clone(cur)
	maps.Copy(next, fields)
	res, err := s.put(t, ref.ID, next, slices.Sorted(maps.Keys(fields)))
	s.mu.Unlock()
	if err == nil {
		s.notify(Change{kind: ref.Kind, before: before, after: res.Record()})
	}
	return res, err
}

// Create adds a record of kind from fields, writes its file and tells every
// hook. A record with no id gets one.
func (s *engine) Create(kind string, fields values.Map) (values.Record, error) {
	t, ok := s.tables[kind]
	if !ok {
		return values.Record{}, fmt.Errorf("config: no config kind %q", kind)
	}
	s.mu.Lock()
	next := maps.Clone(fields)
	if next == nil {
		next = values.Map{}
	}
	if recordID(t.spec, next) == "" {
		next[t.spec.IDField] = fmt.Sprintf("%s-%d", kind, s.rev+1)
	}
	res, err := s.put(t, "", next, slices.Sorted(maps.Keys(next)))
	s.mu.Unlock()
	if err != nil {
		return values.Record{}, err
	}
	s.notify(Change{kind: kind, after: res.Record()})
	return res.Record(), nil
}

// put stores next as an override (replacing the record at oldID when its id
// moved), writes the kind's file and bumps the revision. s.mu is held.
func (s *engine) put(t *table, oldID string, next values.Map, changed []string) (values.SaveResult, error) {
	next, err := normalize(next)
	if err != nil {
		return values.SaveResult{}, fmt.Errorf("config: %s: %w", t.spec.Kind, err)
	}
	id := recordID(t.spec, next)
	if id == "" {
		id = oldID
		next[t.spec.IDField] = id
	}
	overrides := maps.Clone(t.overrides)
	if oldID != "" && oldID != id {
		delete(overrides, oldID)
	}
	overrides[id] = next
	if err := s.persist(t, overrides, id, oldID); err != nil {
		return values.SaveResult{}, err
	}
	t.overrides = overrides
	s.rev++
	return values.NewSaveResult(s.record(t, next), s.rev, changed), nil
}

// Relate adds to (as "kind:id") to from's list property named kind.
func (s *engine) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	rec, err := s.Load(from)
	if err != nil {
		return values.SaveResult{}, err
	}
	list := stringValues(rec.Raw()[kind])
	if !slices.Contains(list, to.String()) {
		list = append(list, to.String())
	}
	return s.Patch(from, values.Map{kind: list})
}

// Unrelate removes to from from's list property named kind.
func (s *engine) Unrelate(kind string, from, to values.Ref) (values.SaveResult, error) {
	rec, err := s.Load(from)
	if err != nil {
		return values.SaveResult{}, err
	}
	list := slices.DeleteFunc(stringValues(rec.Raw()[kind]), func(v string) bool { return v == to.String() || v == to.ID })
	return s.Patch(from, values.Map{kind: list})
}

// Archive sets the record's archiveStatus to archived.
func (s *engine) Archive(ref values.Ref) (values.SaveResult, error) {
	return s.Patch(ref, values.Map{"archiveStatus": "archived"})
}

// Restore sets the record's archiveStatus back to active.
func (s *engine) Restore(ref values.Ref) (values.SaveResult, error) {
	return s.Patch(ref, values.Map{"archiveStatus": "active"})
}

// PageConfig returns the page record id as a values.PageConfig.
func (s *engine) PageConfig(id string) (values.PageConfig, bool, error) {
	rec, err := s.Load(values.Ref{Kind: "page", ID: id})
	if err != nil {
		return values.PageConfig{}, false, nil
	}
	b, err := json.Marshal(rec.Raw())
	if err != nil {
		return values.PageConfig{}, false, fmt.Errorf("config: page %s: %w", id, err)
	}
	var cfg values.PageConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return values.PageConfig{}, false, fmt.Errorf("config: page %s: %w", id, err)
	}
	return cfg, true, nil
}

// setting returns the value of the setting record key.
func (s *engine) setting(key string) (any, bool) {
	rec, err := s.Load(values.Ref{Kind: "setting", ID: key})
	if err != nil {
		return nil, false
	}
	v, ok := rec.Raw()["value"]
	return v, ok
}

// String returns setting key as a string, else fallback.
func (s *engine) String(key, fallback string) string {
	v, _ := s.setting(key)
	return values.Args{"v": v}.String("v", fallback)
}

// Bool returns setting key as a bool, else fallback.
func (s *engine) Bool(key string, fallback bool) bool {
	v, _ := s.setting(key)
	return values.Args{"v": v}.Bool("v", fallback)
}

// Int returns setting key as an int, else fallback.
func (s *engine) Int(key string, fallback int) int {
	v, _ := s.setting(key)
	return values.Args{"v": v}.Int("v", fallback)
}
