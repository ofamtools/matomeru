package data

import (
	"errors"
	"fmt"
	"maps"

	"ofam.dev/ochazuke/core"
)

// OpSource is one field of a served record written back to where its source
// reads it from (a config file), through the kind's RecordWriter. Old and New
// are the values the writer's own layer held before and after, so an undo
// writes the old value back (or removes the field when there was none).
const OpSource = "source"

// RecordWriter writes the records of a noun a record source serves back to
// the source: a field of a harnesses.json or agent_profiles.json entry. The
// store routes every Create, Patch, Archive, Restore and Undo of such a kind
// to it, so the TUI form, record.archive, `mtm <noun> edit` and MCP
// data.patch all change the file, while star, notes, tags and snooze stay on
// the store's shadow record.
type RecordWriter interface {
	// Current returns id's fields as the source serves them (built-in layers
	// included), the fields the writer's own layer (the user's file) holds
	// for id, and whether the source serves id at all.
	Current(kind, id string) (served, owned map[string]any, ok bool, err error)
	// Write sets fields of id's entry in the writer's layer and removes the
	// unset ones; an id the source does not serve yet becomes a new entry,
	// and an entry left with no fields is removed.
	Write(kind, id string, set map[string]any, unset []string) error
	// ArchiveField names the field that archiving sets to true and restoring
	// sets to false ("disabled"); "" keeps archive on the shadow only.
	ArchiveField(kind string) string
}

// recordWritersBox holds the installed writer lookup, swapped atomically.
type recordWritersBox struct {
	lookup func(source string) RecordWriter
}

// SetRecordWriters installs lookup, which returns the writer registered
// under a record source name (the recordSource of a noun file), or nil.
func (s *Store) SetRecordWriters(lookup func(source string) RecordWriter) {
	if lookup == nil {
		s.writers.Store(nil)
		return
	}
	s.writers.Store(&recordWritersBox{lookup: lookup})
}

// writerFor returns the writer of kind's record source, or nil when its
// records are the store's or no writer is registered for its source.
func (s *Store) writerFor(kind string) RecordWriter {
	box := s.writers.Load()
	if box == nil {
		return nil
	}
	schema, ok := s.reg.Get(kind)
	if !ok || schema.RecordSource == "" || schema.RecordSource == RecordSourceStore {
		return nil
	}
	return box.lookup(schema.RecordSource)
}

// SourceWrites reports whether kind's record source has a writer, so edits
// of its fields go to the source's file and not to the shadow record.
func (s *Store) SourceWrites(kind string) bool { return s.writerFor(kind) != nil }

// createInSource writes a new served record's fields through w when the
// source does not serve ref yet, as one entry (applySourceEntry), so one
// undo removes the entry whole; a record it serves already is only
// shadowed (ext.Shadow), so false says the store should create it as usual.
func (t *txn) createInSource(w RecordWriter, ref core.Ref, in CreateInput) (bool, error) {
	if _, _, served, err := w.Current(ref.Kind, ref.ID); err != nil || served {
		return false, err
	}
	entry := make(map[string]any, len(in.Fields))
	for k, v := range in.Fields {
		if v != nil {
			entry[k] = v
		}
	}
	return true, t.apply(FieldChange{Ref: ref, Op: OpSource, New: entry, HasNew: true})
}

// SourceFields is a RecordWriter that writes only some fields of its
// records (a noun's definition keys): a field it does not write (a note, a
// count the registry derives) is kept on the store's shadow record, as the
// field of a served record with no writer is.
type SourceFields interface {
	WritesField(kind, field string) bool
}

// writesField reports whether w writes field of kind's records.
func writesField(w RecordWriter, kind, field string) bool {
	sf, ok := w.(SourceFields)
	return !ok || sf.WritesField(kind, field)
}

// sourceChange turns a patched field of a served record into the changes
// that write it: an OpSource change, plus removing a local override of the
// same field so the file's value shows. The archive status also writes the
// writer's archive field. A value the source already serves is skipped.
func (t *txn) sourceChange(w RecordWriter, rec *Record, ch FieldChange) ([]FieldChange, error) {
	if ch.Op == OpStatus {
		field := w.ArchiveField(rec.Kind)
		if ch.Field != ColArchiveStatus || field == "" {
			return []FieldChange{ch}, nil
		}
		archived := Text(ch.New) == ArchiveArchived
		return []FieldChange{ch, {Ref: ch.Ref, Op: OpSource, Field: field, New: archived, HasNew: true}}, nil
	}
	if !writesField(w, rec.Kind, ch.Field) {
		return []FieldChange{ch}, nil
	}
	served, _, _, err := w.Current(rec.Kind, rec.ID)
	if err != nil {
		return nil, err
	}
	if cur, had := served[ch.Field]; had == ch.HasNew && equalJSON(cur, ch.New) {
		return nil, nil
	}
	out := []FieldChange{{Ref: ch.Ref, Op: OpSource, Field: ch.Field, New: ch.New, HasNew: ch.HasNew}}
	if _, local := rec.Local[ch.Field]; local {
		out = append(out, FieldChange{Ref: ch.Ref, Op: OpLocal, Field: ch.Field})
	}
	return out, nil
}

// applySource writes one OpSource change through the kind's writer and
// records it with the old value the writer's layer held. During an undo or
// redo a value changed since is overwritten and recorded as a Conflict.
func (t *txn) applySource(ch FieldChange) error {
	w := t.s.writerFor(ch.Ref.Kind)
	if w == nil {
		return fmt.Errorf("data: no writer serves %s", ch.Ref.Kind)
	}
	_, owned, _, err := w.Current(ch.Ref.Kind, ch.Ref.ID)
	if err != nil {
		return err
	}
	cur, had := owned[ch.Field]
	if !ch.HasNew {
		ch.New = nil
	}
	if t.check && (had != ch.HadOld || !equalJSON(cur, ch.Old)) {
		t.conflict(Conflict{Kind: ConflictUndo, Ref: ch.Ref, Field: ch.Field, Expected: ch.Old, Actual: cur,
			Message: "value changed since; overwritten"})
	}
	ch.Old, ch.HadOld = cur, had
	if had == ch.HasNew && equalJSON(cur, ch.New) {
		return nil
	}
	set, unset := map[string]any{}, []string(nil)
	if ch.HasNew {
		set[ch.Field] = ch.New
	} else {
		unset = []string{ch.Field}
	}
	if err := w.Write(ch.Ref.Kind, ch.Ref.ID, set, unset); err != nil {
		return fmt.Errorf("data: write %s %s: %w", RefText(ch.Ref), ch.Field, err)
	}
	// Record what the layer holds now (a writer may drop a value equal to
	// a built-in's), so an undo compares and restores the real state.
	if _, after, _, err := w.Current(ch.Ref.Kind, ch.Ref.ID); err == nil {
		ch.New, ch.HasNew = after[ch.Field]
	}
	t.touched[ch.Ref] = true
	t.changes = append(t.changes, ch)
	return nil
}

// applyRouted applies ch, writing a served kind's fields and archive field
// through its writer (sourceChange) instead of the shadow.
func (t *txn) applyRouted(ch FieldChange) error {
	w := t.s.writerFor(ch.Ref.Kind)
	if w == nil {
		return t.apply(ch)
	}
	rec, err := t.s.loadRecord(t.tx, ch.Ref)
	if err != nil {
		return err
	}
	changes, err := t.sourceChange(w, rec, ch)
	if err != nil {
		return err
	}
	for _, c := range changes {
		if err := t.apply(c); err != nil {
			return err
		}
	}
	return nil
}

// createRouted writes a new served record to its source first (when its
// kind has a writer and the source does not serve it yet), then creates the
// store's record, which is the shadow of the served one.
func (t *txn) createRouted(ref core.Ref, in CreateInput, actor core.Actor) error {
	if err := t.claimID(ref, &in); err != nil {
		return err
	}
	if w := t.s.writerFor(ref.Kind); w != nil {
		own, _ := splitUniversal(in) // the source keeps the noun's own fields
		if _, err := t.createInSource(w, ref, own); err != nil {
			return err
		}
	}
	return t.createRecord(ref, in, actor)
}

// applySourceEntry writes an OpSource change with no Field: the whole entry
// of the writer's layer. New (a field map) replaces what the layer holds
// for the record, and no New removes the entry (every field unset, which
// the writer contract turns into removing it). Old keeps what the layer
// held, so an undo of a removal writes the entry back.
func (t *txn) applySourceEntry(ch FieldChange) error {
	w := t.s.writerFor(ch.Ref.Kind)
	if w == nil {
		return fmt.Errorf("data: no writer serves %s", ch.Ref.Kind)
	}
	_, owned, _, err := w.Current(ch.Ref.Kind, ch.Ref.ID)
	if err != nil {
		return err
	}
	newFields, _ := ch.New.(map[string]any)
	if !ch.HasNew {
		newFields = nil
	}
	t.checkEntry(ch, owned)
	ch.Old, ch.HadOld = maps.Clone(owned), len(owned) > 0
	unset := entryUnset(owned, newFields)
	if len(unset) == 0 && len(newFields) == 0 {
		return nil
	}
	if err := w.Write(ch.Ref.Kind, ch.Ref.ID, newFields, unset); err != nil {
		return fmt.Errorf("data: write %s: %w", RefText(ch.Ref), err)
	}
	ch.New, ch.HasNew = newFields, len(newFields) > 0
	if !ch.HasNew {
		ch.New = nil
	}
	t.touched[ch.Ref] = true
	t.changes = append(t.changes, ch)
	return nil
}

// checkEntry records an undo conflict when the entry the writer's layer
// holds now is not the one ch expected.
func (t *txn) checkEntry(ch FieldChange, owned map[string]any) {
	same := ch.HadOld == (len(owned) > 0) && (!ch.HadOld || equalJSON(owned, ch.Old))
	if t.check && !same {
		t.conflict(Conflict{Kind: ConflictUndo, Ref: ch.Ref, Expected: ch.Old, Actual: owned,
			Message: "entry changed since; overwritten"})
	}
}

// entryUnset lists the fields of owned that newFields does not keep.
func entryUnset(owned, newFields map[string]any) []string {
	var unset []string
	for k := range owned {
		if _, keep := newFields[k]; !keep {
			unset = append(unset, k)
		}
	}
	return unset
}

// deleteInSource removes ref's entry from its kind's writer, when the kind
// has one and serves ref, as one undoable OpSource change (applySourceEntry),
// and reports whether the store keeps a record (a shadow) of ref to delete
// too. With no writer, a ref the store does not keep is ErrNotFound.
func (t *txn) deleteInSource(ref core.Ref) (bool, error) {
	_, err := t.s.loadRecord(t.tx, ref)
	stored := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		return false, err
	}
	w := t.s.writerFor(ref.Kind)
	if w == nil {
		return stored, err
	}
	_, owned, served, werr := w.Current(ref.Kind, ref.ID)
	if werr != nil {
		return false, werr
	}
	if !served && !stored {
		return false, ErrNotFound
	}
	if len(owned) > 0 {
		if err := t.apply(FieldChange{Ref: ref, Op: OpSource}); err != nil {
			return false, err
		}
	}
	return stored, nil
}
