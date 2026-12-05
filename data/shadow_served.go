package data

import (
	"errors"

	"ofam.dev/ochazuke/core"
)

// ExternalRawReader is an ExternalReader that can also hand over one served
// record exactly as its source serves it, with no shadow laid over it and no
// read of the store (a write is open when it is asked).
type ExternalRawReader interface {
	// ExternalRaw returns the served record of kind with id, and whether the
	// reader holds it. It is called from any goroutine.
	ExternalRaw(kind, id string) (Record, bool)
}

// ServedRaw returns the record ref names as its source serves it (no shadow
// laid over it), when the installed reader holds one: what a record writer
// reads the served layers from.
func (s *Store) ServedRaw(ref core.Ref) (Record, bool) { return s.servedRaw(ref) }

// WriteOpen reports whether a write's transaction is open: a reader that
// would read the store to load its sources answers nothing then (a read of
// the store waits for the write, which waits for the reader).
func (s *Store) WriteOpen() bool { return s.writeOpen.Load() }

// readServed reads, before a write opens, the served record of each change
// that goes through a record writer (OpSource): a writer reads what its
// source serves while it writes, and a reader that loads its sources on the
// first read (the CLI's) must not load them inside the write.
func (s *Store) readServed(changes []FieldChange) {
	for _, ch := range changes {
		if ch.Op == OpSource {
			s.servedRaw(ch.Ref)
		}
	}
}

// servedRaw returns the record ref names as its source serves it, when the
// installed reader holds one.
func (s *Store) servedRaw(ref core.Ref) (Record, bool) {
	box := s.external.Load()
	if box == nil || ref.Kind == "" || ref.ID == "" {
		return Record{}, false
	}
	rr, ok := box.reader.(ExternalRawReader)
	if !ok {
		return Record{}, false
	}
	return rr.ExternalRaw(ref.Kind, ref.ID)
}

// shadowServed makes the store's shadow of a served record the moment a write
// needs one to put something on (a flag, a relation, a note, a local edit),
// inside the same change set as that write, so one undo takes back the write
// and the shadow together. A ref the store keeps, that no source serves, or
// an undo or redo (which replays what a change set holds) is left as it is.
// Opening or showing a record never comes here.
func (t *txn) shadowServed(ref core.Ref) error {
	if t.check || ref.Kind == "" || ref.ID == "" {
		return nil
	}
	if _, err := t.s.loadRecord(t.tx, ref); err == nil {
		return nil
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	served, ok := t.s.servedRaw(ref)
	if !ok {
		return nil
	}
	sourceOwned := make(map[string]bool, len(served.Fields))
	for name := range served.Fields {
		sourceOwned[name] = true
	}
	return t.createRecord(ref, CreateInput{Kind: ref.Kind, ID: ref.ID, Fields: served.Fields, SourceOwned: sourceOwned}, t.actor)
}

// shadowForWrite shadows the served records a change writes to: the record
// whose field, local override or status it sets, and both ends of a relation
// it adds.
func (t *txn) shadowForWrite(ch FieldChange) error {
	switch ch.Op {
	case OpField, OpLocal, OpStatus:
		return t.shadowServed(ch.Ref)
	case OpRelate:
		if err := t.shadowServed(ch.Ref); err != nil {
			return err
		}
		if rel, err := decodeAs[Relation](ch.New); err == nil {
			return t.shadowServed(rel.To)
		}
	}
	return nil
}
