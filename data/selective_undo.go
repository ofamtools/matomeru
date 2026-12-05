package data

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// What a targeted undo or redo does with a change a later change set also
// made (the setting undo.onLater).
const (
	// UndoOnLaterKeep takes back everything a later change set did not touch
	// again; each field (or relation, or record) a later change set touched
	// keeps its later value and is recorded as a ConflictKept on the undo.
	UndoOnLaterKeep = "keep"
	// UndoOnLaterOverwrite puts every old value back and records what it
	// overwrote (Store.Undo).
	UndoOnLaterOverwrite = "overwrite"
	// UndoOnLaterRefuse refuses when a later change set touched the same
	// record or relation (Store.UndoChangeSet).
	UndoOnLaterRefuse = "refuse"
)

// UndoOnLaterValues lists the values of undo.onLater, the default first.
func UndoOnLaterValues() []string {
	return []string{UndoOnLaterKeep, UndoOnLaterOverwrite, UndoOnLaterRefuse}
}

// UndoResult is what a targeted undo or redo wrote. ChangeSet is nil when
// there was nothing left to change. Kept lists the changes left alone
// because a later change set made them again (rule keep); they are also on
// ChangeSet.Conflicts when a change set was written.
type UndoResult struct {
	ChangeSet *ChangeSet `json:"changeSet,omitempty"`
	Kept      []Conflict `json:"kept,omitempty"`
}

// UndoChangeSetWith takes back change set n alone, leaving later change sets
// in place, by the rule onLater (keep, overwrite or refuse; empty is keep).
func (s *Store) UndoChangeSetWith(n int64, actor core.Actor, onLater string) (UndoResult, error) {
	switch normalizeOnLater(onLater) {
	case UndoOnLaterOverwrite:
		cs, err := s.Undo(n, actor)
		return UndoResult{ChangeSet: cs}, err
	case UndoOnLaterRefuse:
		cs, err := s.UndoChangeSet(n, actor)
		return UndoResult{ChangeSet: cs}, err
	}
	target, err := s.ChangeSet(n)
	if err != nil {
		return UndoResult{}, err
	}
	if target.Action == "undo" || target.Action == "redo" {
		return UndoResult{}, fmt.Errorf("%w: change set #%d is an %s; redo it instead", ErrNotFound, n, target.Action)
	}
	return s.revertKeepingLater("undo", target, actor)
}

// RedoChangeSetWith re-applies what an undo took back. n is the undo's
// number or the number of the change set it undid (its latest undo is used).
// A redo re-applies only the changes the undo made.
func (s *Store) RedoChangeSetWith(n int64, actor core.Actor, onLater string) (UndoResult, error) {
	target, err := s.ChangeSet(n)
	if err != nil {
		return UndoResult{}, err
	}
	if target.Action != "undo" {
		undo, err := s.latestUndoOf(n)
		if err != nil {
			return UndoResult{}, err
		}
		target = undo
	}
	switch normalizeOnLater(onLater) {
	case UndoOnLaterOverwrite:
		cs, err := s.Redo(target.Number, actor)
		return UndoResult{ChangeSet: cs}, err
	case UndoOnLaterRefuse:
		cs, err := s.RedoChangeSet(target.Number, actor)
		return UndoResult{ChangeSet: cs}, err
	}
	return s.revertKeepingLater("redo", target, actor)
}

// UndoTo takes back change set n and every later active change set of the
// same actor, newest first, each as its own undo (undo back to a point).
// It stops at the first error and returns what it wrote before it.
func (s *Store) UndoTo(n int64, actor core.Actor, onLater string) ([]UndoResult, error) {
	target, err := s.ChangeSet(n)
	if err != nil {
		return nil, err
	}
	sets, err := s.ChangeSetsSince(n - 1)
	if err != nil {
		return nil, err
	}
	slices.Reverse(sets)
	undone, _ := UndoStateOf(sets)
	var out []UndoResult
	for _, cs := range sets {
		if cs.Number < n || cs.Action == "undo" || cs.Action == "redo" || undone[cs.Number] > 0 || !sameActor(cs.Actor, target.Actor) {
			continue
		}
		res, err := s.UndoChangeSetWith(cs.Number, actor, onLater)
		if err != nil {
			return out, err
		}
		out = append(out, res)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: change set #%d and the later ones of %s are already undone", ErrNotFound, n, actorText(target.Actor))
	}
	return out, nil
}

func (s *Store) latestUndoOf(n int64) (*ChangeSet, error) {
	sets, err := s.ChangeSetsSince(n)
	if err != nil {
		return nil, err
	}
	for i := len(sets) - 1; i >= 0; i-- {
		if sets[i].Action == "undo" && sets[i].UndoOf == n {
			return &sets[i], nil
		}
	}
	return nil, fmt.Errorf("%w: change set %d has no undo to redo", ErrNotFound, n)
}

func normalizeOnLater(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if slices.Contains(UndoOnLaterValues(), v) {
		return v
	}
	return UndoOnLaterKeep
}

func actorText(a core.Actor) string {
	if a.ID == "" {
		return a.Kind
	}
	return a.Kind + ":" + a.ID
}

// revertKeepingLater writes the inverse of target (action undo or redo),
// leaving out every change a later active change set made again. Each left
// out change is a ConflictKept on the written change set. A change set is
// written even when every change was kept, so the target counts as taken
// back and its conflicts stay visible.
func (s *Store) revertKeepingLater(action string, target *ChangeSet, actor core.Actor) (UndoResult, error) {
	fp, err := s.laterFootprintOf(action, target)
	if err != nil {
		return UndoResult{}, err
	}
	var apply []FieldChange
	var kept []Conflict
	for _, inv := range invert(target.Changes) {
		if by := fp.touchedBy(inv); by != nil {
			kept = append(kept, s.keptConflict(inv, by))
			continue
		}
		apply = append(apply, inv)
	}
	summary := fmt.Sprintf("%s #%d: %s", action, target.Number, target.Summary)
	s.readServed(apply)
	cs, err := s.write(actor, action, summary, target.Number, true, func(t *txn) error {
		for _, c := range kept {
			t.conflict(c)
		}
		for _, ch := range apply {
			if err := t.apply(ch); err != nil {
				return err
			}
		}
		return nil
	})
	return UndoResult{ChangeSet: cs, Kept: kept}, err
}

// laterFootprintOf reads every change set newer than target and returns
// what the active ones touched. It reports ErrNotFound when target is
// already undone (an undo) or already redone (a redo).
func (s *Store) laterFootprintOf(action string, target *ChangeSet) (*laterFootprint, error) {
	later, err := s.ChangeSetsSince(target.Number)
	if err != nil {
		return nil, err
	}
	slices.Reverse(later) // newest first
	undone, redone := UndoStateOf(later)
	switch {
	case action == "undo" && undone[target.Number] > 0:
		return nil, fmt.Errorf("%w: change set #%d is already undone", ErrNotFound, target.Number)
	case action == "redo" && redone[target.Number]:
		return nil, fmt.Errorf("%w: undo #%d was already redone", ErrNotFound, target.Number)
	}
	fp := newLaterFootprint()
	for i := len(later) - 1; i >= 0; i-- { // oldest first: the newest writer wins
		cs := &later[i]
		if cs.Action == "undo" || cs.Action == "redo" || undone[cs.Number] > 0 {
			continue
		}
		fp.add(cs)
	}
	return fp, nil
}

// keptConflict describes a change left alone because by made it later.
func (s *Store) keptConflict(inv FieldChange, by *ChangeSet) Conflict {
	c := Conflict{Kind: ConflictKept, Ref: inv.Ref, Field: inv.Field, Expected: inv.New}
	what := "it"
	switch inv.Op {
	case OpField, OpLocal, OpStatus:
		if rec, err := s.Get(inv.Ref); err == nil {
			c.Actual = keptCurrentValue(rec, inv)
		}
		what = inv.Field
	case OpRelate, OpUnrelate:
		if rf, ok := changeRelationFootprint(inv); ok {
			what = "relation " + rf.kind + " → " + RefText(rf.to)
		}
	case OpCreate, OpDelete:
		what = "the record"
	}
	c.Message = fmt.Sprintf("%s of %s changed later by #%d (%s); kept", what, RefText(inv.Ref), by.Number, by.Summary)
	return c
}

func keptCurrentValue(rec *Record, inv FieldChange) any {
	switch inv.Op {
	case OpLocal:
		return rec.Local[inv.Field]
	case OpStatus:
		switch inv.Field {
		case ColArchiveStatus:
			return rec.ArchiveStatus
		case ColStarStatus:
			return rec.StarStatus
		case ColSnoozedUntil:
			if rec.SnoozedUntil != nil {
				return rec.SnoozedUntil.Format(TimeFormat)
			}
			return nil
		}
	}
	return rec.Fields[inv.Field]
}

// laterFootprint is what later active change sets touched, at field level:
// each value change by (record, op, field), each relation by its triple, and
// each created or deleted record whole. Each entry names the newest change
// set that touched it.
type laterFootprint struct {
	fields map[fieldFootprint]*ChangeSet
	rels   map[relationFootprint]*ChangeSet
	whole  map[core.Ref]*ChangeSet // created or deleted later
	any    map[core.Ref]*ChangeSet // any value change to the record
}

type fieldFootprint struct {
	ref   core.Ref
	op    string
	field string
}

func newLaterFootprint() *laterFootprint {
	return &laterFootprint{
		fields: map[fieldFootprint]*ChangeSet{},
		rels:   map[relationFootprint]*ChangeSet{},
		whole:  map[core.Ref]*ChangeSet{},
		any:    map[core.Ref]*ChangeSet{},
	}
}

func (f *laterFootprint) add(cs *ChangeSet) {
	for _, ch := range cs.Changes {
		if isUndoBookkeepingChange(ch) {
			continue
		}
		if rf, ok := changeRelationFootprint(ch); ok {
			f.rels[rf] = cs // a later relation does not keep its record: a delete takes it along, as before
			continue
		}
		switch ch.Op {
		case OpCreate, OpDelete:
			f.whole[ch.Ref] = cs
		default:
			f.fields[fieldFootprint{ref: ch.Ref, op: ch.Op, field: ch.Field}] = cs
		}
		f.any[ch.Ref] = cs
	}
}

// touchedBy returns the later change set that made inv's change again, or
// nil when inv can be applied without undoing a later change.
func (f *laterFootprint) touchedBy(inv FieldChange) *ChangeSet {
	if isUndoBookkeepingChange(inv) {
		return nil
	}
	if rf, ok := changeRelationFootprint(inv); ok {
		return firstSet(f.rels[rf], f.whole[rf.from], f.whole[rf.to])
	}
	switch inv.Op {
	case OpCreate, OpDelete:
		return firstSet(f.whole[inv.Ref], f.any[inv.Ref])
	}
	return firstSet(f.fields[fieldFootprint{ref: inv.Ref, op: inv.Op, field: inv.Field}], f.whole[inv.Ref])
}

func firstSet(sets ...*ChangeSet) *ChangeSet {
	for _, cs := range sets {
		if cs != nil {
			return cs
		}
	}
	return nil
}
