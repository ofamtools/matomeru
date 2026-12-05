package data

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"ofam.dev/ochazuke/core"
)

// The relations a duplicate copies (DuplicateInput.Relations): none, the
// ones the record points from (its project, its tags, its context), or every
// relation in both directions (notes about it, records that link to it).
const (
	DuplicateRelationsNone     = "none"
	DuplicateRelationsOutgoing = "outgoing"
	DuplicateRelationsAll      = "all"
)

// DuplicateInput says how to copy a record: the new ID (empty: a new random
// ID, or "<id>-copy" for a noun whose ID is one of its fields) and which
// relations the copy gets (DuplicateRelations*; empty is outgoing).
type DuplicateInput struct {
	Ref       core.Ref
	ID        string
	Relations string
}

// DuplicateResult says what a duplicate made: the original, the copy and how
// many relations the copy got.
type DuplicateResult struct {
	From      core.Ref `json:"from"`
	To        core.Ref `json:"to"`
	Relations int      `json:"relations"`
}

// Duplicate copies the record at in.Ref into a new record of the same kind:
// its values (local overrides laid over the source values) and, by
// in.Relations, its relations. The copy's own statuses start fresh, as a new
// record's do. A record a source serves through a writer is copied into the
// writer's layer (createRouted), so a config-file entry gets a new entry. It
// is one change set: one undo removes the copy and its relations.
func (s *Store) Duplicate(in DuplicateInput, actor core.Actor) (*DuplicateResult, *ChangeSet, error) {
	from := in.Ref
	if from.Kind == "" || from.ID == "" {
		return nil, nil, errors.New("data: duplicate needs a record")
	}
	orig, err := s.duplicateSource(from)
	if err != nil {
		return nil, nil, err
	}
	to, err := s.duplicateRef(from, strings.TrimSpace(in.ID))
	if err != nil {
		return nil, nil, err
	}
	res := &DuplicateResult{From: from, To: to}
	summary := "duplicate " + RefText(from) + " as " + RefText(to)
	cs, err := s.write(actor, "duplicate", summary, 0, false, func(t *txn) error {
		fields := maps.Clone(orig.MergedFields())
		if err := t.createRouted(to, CreateInput{Kind: to.Kind, ID: to.ID, Fields: fields}, actor); err != nil {
			return err
		}
		n, err := t.copyRelations(from, to, in.Relations)
		res.Relations = n
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return res, cs, nil
}

// duplicateSource is the record to copy: the store's, else what its source
// serves, else what its writer's layer holds.
func (s *Store) duplicateSource(ref core.Ref) (*Record, error) {
	rec, err := s.Get(ref)
	if err == nil {
		return rec, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if raw, ok := s.servedRaw(ref); ok {
		return &raw, nil
	}
	if w := s.writerFor(ref.Kind); w != nil {
		if served, _, ok, werr := w.Current(ref.Kind, ref.ID); werr != nil {
			return nil, werr
		} else if ok {
			return &Record{Kind: ref.Kind, ID: ref.ID, Fields: served}, nil
		}
	}
	return nil, err
}

// duplicateRef is the identity of the copy: id when given, else a new random
// ID, or for a noun whose ID is one of its fields the first free of
// "<id>-copy", "<id>-copy-2", ...
func (s *Store) duplicateRef(from core.Ref, id string) (core.Ref, error) {
	if id != "" {
		return core.Ref{Kind: from.Kind, ID: id}, nil
	}
	schema, _ := s.reg.Get(from.Kind)
	if len(schema.IDFields) == 0 {
		return core.Ref{Kind: from.Kind, ID: newID()}, nil
	}
	for n := 1; n < 1000; n++ {
		cand := from.ID + "-copy"
		if n > 1 {
			cand = fmt.Sprintf("%s-copy-%d", from.ID, n)
		}
		ref := core.Ref{Kind: from.Kind, ID: cand}
		if _, err := s.Get(ref); err == nil {
			continue
		}
		if _, served := s.servedRaw(ref); served {
			continue
		}
		return ref, nil
	}
	return core.Ref{Kind: from.Kind, ID: newID()}, nil
}

// copyRelations gives to a copy of from's relations, by which: outgoing (the
// default), all, or none. A relation of from to itself becomes one of to to
// itself. It returns how many relations it copied.
func (t *txn) copyRelations(from, to core.Ref, which string) (int, error) {
	dir := Outgoing
	switch strings.TrimSpace(which) {
	case DuplicateRelationsNone:
		return 0, nil
	case DuplicateRelationsAll:
		dir = Both
	}
	rels, err := relationsOf(t.tx, from, "", dir)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, rel := range rels {
		copied := Relation{From: retargetEnd(rel.From, from, to), Kind: rel.Kind, To: retargetEnd(rel.To, from, to),
			Meta: maps.Clone(rel.Meta)}
		if err := t.apply(FieldChange{Ref: copied.From, Op: OpRelate, New: copied}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
