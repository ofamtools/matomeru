package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/values"
)

// Change is one config change told to OnReload subscribers: a record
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

func (c Change) event() events.Event {
	ref := values.Ref{Kind: c.kind}
	if after, ok := c.After(); ok {
		ref = after.Ref()
	}
	return events.Event{Topic: configReloaded, Subject: ref, Payload: values.Map{"change": c}}
}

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
	before, res, err := s.patch(ref, fields)
	if err == nil {
		s.notify(Change{kind: ref.Kind, before: before, after: res.Record()})
	}
	return res, err
}

func (s *engine) patch(ref values.Ref, fields values.Map) (values.Record, values.SaveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tables[ref.Kind]
	if !ok {
		return values.Record{}, values.SaveResult{}, fmt.Errorf("config: no config kind %q", ref.Kind)
	}
	cur, ok := t.Merge(ref.ID)
	if !ok {
		return values.Record{}, values.SaveResult{}, fmt.Errorf("config: no %s", ref)
	}
	before := t.record(cur, s, s)
	next := maps.Clone(cur)
	maps.Copy(next, fields)
	res, err := s.put(t, ref.ID, next, slices.Sorted(maps.Keys(fields)))
	return before, res, err
}

// Create adds a record of kind from fields, writes its file and tells every
// hook. A record with no id gets one.
func (s *engine) Create(kind string, fields values.Map) (values.Record, error) {
	res, err := s.create(kind, fields)
	if err != nil {
		return values.Record{}, err
	}
	rec := res.Record()
	s.notify(Change{kind: kind, after: rec})
	return rec, nil
}

func (s *engine) create(kind string, fields values.Map) (values.SaveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tables[kind]
	if !ok {
		return values.SaveResult{}, fmt.Errorf("config: no config kind %q", kind)
	}
	next := t.EnsureID(fields, s.rev+1)
	return s.put(t, "", next, slices.Sorted(maps.Keys(next)))
}

// put stages and persists an override before changing the live table. s.mu
// is held until it finishes.
func (s *engine) put(t *KindTable, oldID string, next values.Map, changed []string) (values.SaveResult, error) {
	next, err := normalize(next)
	if err != nil {
		return values.SaveResult{}, fmt.Errorf("config: %s: %w", t.Kind(), err)
	}
	id, staged := t.StageOverride(oldID, next)
	if err := s.files.WriteOverrides(t.specForFiles(), staged, id, oldID); err != nil {
		return values.SaveResult{}, err
	}
	t.ReplaceOverrides(staged)
	s.rev++
	return values.NewSaveResult(t.record(staged[id], s, s), s.rev, changed), nil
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
