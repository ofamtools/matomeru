package data

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// RetypeResult says what a retype did: the record's old and new identity
// (the ID stays), the declared props of the new kind it gained with their
// default, and how many relations and references of other records followed.
type RetypeResult struct {
	From      core.Ref `json:"from"`
	To        core.Ref `json:"to"`
	Defaulted []string `json:"defaulted"`
	Relations int      `json:"relations"`
	Inbound   int      `json:"inbound"`
}

// Retype gives the record at ref the kind kind, keeping its ID, values,
// local overrides, statuses and creation time. Props kind does not declare
// stay on the record; props kind declares and the record lacks get their
// declared default (a prop with no default stays unset, as on create).
// Relations in both directions, references held in other records' fields
// and local overrides, and the record's change history index follow it.
// The new kind's link rules run as on create. It is one change set, so one
// undo gives the record its old kind back. The result's change set is nil
// when the record already has kind. A record another source serves is
// moved copy-on-write (txn.moveSourceEntry).
func (s *Store) Retype(ref core.Ref, kind string, actor core.Actor) (*RetypeResult, *ChangeSet, error) {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return nil, nil, errors.New("data: retype needs a kind")
	}
	to := core.Ref{Kind: kind, ID: ref.ID}
	res := &RetypeResult{From: ref, To: to, Defaulted: []string{}}
	if ref.Kind == kind {
		if _, err := s.Get(ref); err != nil {
			return nil, nil, err
		}
		return res, nil, nil
	}
	summary := "retype " + RefText(ref) + " to " + kind
	cs, err := s.write(actor, "retype", summary, 0, false, func(t *txn) error { return t.move(ref, to, res) })
	if err != nil {
		return nil, nil, err
	}
	return res, cs, nil
}

// move gives the record at from the identity to (another kind, another ID
// or both): the record, its relations in both directions, the references
// other records hold to it and its history index follow, as the changes of
// the one change set t is writing.
func (t *txn) move(from, to core.Ref, res *RetypeResult) error {
	rec, err := t.s.loadRecord(t.tx, from)
	if err != nil {
		return err
	}
	if err := t.requireFree(to); err != nil {
		return err
	}
	served, err := t.moveSourceEntry(from, to)
	if err != nil {
		return err
	}
	rels, err := relationsOf(t.tx, from, "", Both)
	if err != nil {
		return err
	}
	for _, rel := range rels {
		if err := t.apply(FieldChange{Ref: rel.From, Op: OpUnrelate, Old: rel}); err != nil {
			return err
		}
	}
	if res.Inbound, err = t.retypeInbound(from, to); err != nil {
		return err
	}
	if err := t.apply(FieldChange{Ref: from, Op: OpDelete}); err != nil {
		return err
	}
	if err := t.apply(FieldChange{Ref: to, Op: OpCreate, New: t.movedRecord(*rec, to, served, res)}); err != nil {
		return err
	}
	if err := t.moveRelations(rels, from, to); err != nil {
		return err
	}
	res.Relations = len(rels)
	// The new kind's link rules run as they do on create.
	if err := t.deriveLinks(to, nil); err != nil {
		return err
	}
	// The history index lists the old identity's change sets under the new
	// one too, so the record's timeline reads on across its kinds.
	_, err = t.tx.Exec("INSERT OR IGNORE INTO change_targets (change_set, kind, id) SELECT change_set, ?, ? FROM change_targets WHERE kind = ? AND id = ?",
		to.Kind, to.ID, from.Kind, from.ID)
	return err
}

// movedRecord is rec under the identity to: its own references follow, the
// values its source served win over the shadow's older copy, and a new kind
// brings its defaults.
func (t *txn) movedRecord(rec Record, to core.Ref, served map[string]any, res *RetypeResult) Record {
	from, next := rec.Ref(), rec
	next.Kind, next.ID = to.Kind, to.ID
	next.Fields, _ = retargetRef(rec.Fields, from, to).(map[string]any)
	maps.Copy(next.Fields, served)
	if rec.Local != nil {
		next.Local, _ = retargetRef(rec.Local, from, to).(map[string]any)
	}
	if from.Kind != to.Kind {
		t.applyKindDefaults(&next, to.Kind, res)
	}
	return next
}

// moveSourceEntry moves what a record source other than the store holds of
// from, copy-on-write: the entry of the user's layer (when there is one) is
// removed, and when to's kind has a writer the fields the source served are
// written as to's entry. A built-in entry has nothing to remove, so it
// stays and to is a copy of it. It returns the fields the source served, so
// the store's record of to carries them too.
func (t *txn) moveSourceEntry(from, to core.Ref) (map[string]any, error) {
	w := t.s.writerFor(from.Kind)
	if w == nil {
		return nil, nil
	}
	served, owned, _, err := w.Current(from.Kind, from.ID)
	if err != nil {
		return nil, err
	}
	if len(owned) > 0 {
		if err := t.apply(FieldChange{Ref: from, Op: OpSource}); err != nil {
			return nil, err
		}
	}
	if tw := t.s.writerFor(to.Kind); tw != nil && len(served) > 0 {
		if _, _, taken, err := tw.Current(to.Kind, to.ID); err != nil {
			return nil, err
		} else if !taken {
			if err := t.apply(FieldChange{Ref: to, Op: OpSource, New: maps.Clone(served), HasNew: true}); err != nil {
				return nil, err
			}
		}
	}
	return served, nil
}

// requireFree fails with ErrExists when a record already has the identity ref.
func (t *txn) requireFree(ref core.Ref) error {
	_, err := t.s.loadRecord(t.tx, ref)
	if err == nil {
		return fmt.Errorf("%w: %s", ErrExists, RefText(ref))
	}
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}

// applyKindDefaults fills the fields of next the new kind defaults and next
// leaves unset, noting their names in res.
func (t *txn) applyKindDefaults(next *Record, kind string, res *RetypeResult) {
	schema, ok := t.s.reg.Get(kind)
	if !ok {
		return
	}
	for _, f := range schema.Fields {
		if _, set := next.Fields[f.Name]; !set && f.Default != nil {
			next.Fields[f.Name] = f.Default
			res.Defaulted = append(res.Defaulted, f.Name)
		}
	}
}

// moveRelations re-creates rels with from's identity replaced by to's.
func (t *txn) moveRelations(rels []Relation, from, to core.Ref) error {
	for _, rel := range rels {
		moved := rel
		moved.From, moved.To = retargetEnd(rel.From, from, to), retargetEnd(rel.To, from, to)
		if err := t.apply(FieldChange{Ref: moved.From, Op: OpRelate, New: moved}); err != nil {
			return err
		}
	}
	return nil
}

// retypeInbound rewrites every reference to from held in another record's
// fields or local overrides so it names to, and returns how many records
// changed.
// inboundHit is one reference to rewrite: the record, the change op, the field
// and its retargeted value.
type inboundHit struct {
	ref   core.Ref
	op    string
	field string
	value any
}

func (t *txn) retypeInbound(from, to core.Ref) (int, error) {
	pattern := "%" + likeEscape(from.ID) + "%"
	hits, err := t.inboundFieldHits(pattern, from, to)
	if err != nil {
		return 0, err
	}
	local, err := t.inboundLocalHits(pattern, from, to)
	if err != nil {
		return 0, err
	}
	hits = append(hits, local...)
	slices.SortFunc(hits, func(a, b inboundHit) int {
		return strings.Compare(RefText(a.ref)+"\x00"+a.op+"\x00"+a.field, RefText(b.ref)+"\x00"+b.op+"\x00"+b.field)
	})
	changed := map[core.Ref]bool{}
	for _, h := range hits {
		if err := t.apply(FieldChange{Ref: h.ref, Op: h.op, Field: h.field, New: h.value, HasNew: true}); err != nil {
			return 0, err
		}
		changed[h.ref] = true
	}
	return len(changed), nil
}

// inboundFieldHits finds the fields of other records that name from.
func (t *txn) inboundFieldHits(pattern string, from, to core.Ref) ([]inboundHit, error) {
	var hits []inboundHit
	rows, err := t.tx.Query(`SELECT kind, id, fields FROM records WHERE fields LIKE ? ESCAPE '\'`, pattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref core.Ref
		var raw string
		if err := rows.Scan(&ref.Kind, &ref.ID, &raw); err != nil {
			return nil, err
		}
		if ref == from {
			continue
		}
		var fields map[string]any
		if err := json.Unmarshal([]byte(raw), &fields); err != nil {
			return nil, fmt.Errorf("data: fields of %s: %w", RefText(ref), err)
		}
		for name, v := range fields {
			nv := retargetRef(v, from, to)
			if v == from.ID && t.namesByID(ref.Kind, name, from, to) {
				nv = to.ID
			}
			if !equalJSON(nv, v) {
				hits = append(hits, inboundHit{ref: ref, op: OpField, field: name, value: nv})
			}
		}
	}
	return hits, rows.Err()
}

// namesByID reports whether the text field name of kind's records names a
// record of from's kind by its bare ID (a string field with refKinds), so a
// re-key of from within its kind rewrites it.
func (t *txn) namesByID(kind, name string, from, to core.Ref) bool {
	if from.Kind != to.Kind {
		return false
	}
	schema, ok := t.s.reg.Get(kind)
	if !ok {
		return false
	}
	for _, f := range schema.Fields {
		if f.Name == name {
			return slices.Contains(f.RefKinds, from.Kind)
		}
	}
	return false
}

// inboundLocalHits finds the local overrides of other records that name from.
func (t *txn) inboundLocalHits(pattern string, from, to core.Ref) ([]inboundHit, error) {
	var hits []inboundHit
	rows, err := t.tx.Query(`SELECT kind, id, field, value FROM local_overrides WHERE value LIKE ? ESCAPE '\'`, pattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref core.Ref
		var field, raw string
		if err := rows.Scan(&ref.Kind, &ref.ID, &field, &raw); err != nil {
			return nil, err
		}
		if ref == from {
			continue
		}
		var v any
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			return nil, fmt.Errorf("data: local override %s.%s: %w", RefText(ref), field, err)
		}
		if nv := retargetRef(v, from, to); !equalJSON(nv, v) {
			hits = append(hits, inboundHit{ref: ref, op: OpLocal, field: field, value: nv})
		}
	}
	return hits, rows.Err()
}

// retargetRef returns v with every stored reference to from ({kind, id} or
// the text "kind:id", at any depth of lists and objects) naming to instead.
// Other values are returned as they are.
func retargetRef(v any, from, to core.Ref) any {
	switch x := v.(type) {
	case map[string]any:
		if ref, ok := AsRef(x); ok && ref == from {
			out := maps.Clone(x)
			out["kind"], out["id"] = to.Kind, to.ID
			return out
		}
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = retargetRef(item, from, to)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = retargetRef(item, from, to)
		}
		return out
	case string:
		if x == RefText(from) {
			return RefText(to)
		}
	}
	return v
}

func retargetEnd(end, from, to core.Ref) core.Ref {
	if end == from {
		return to
	}
	return end
}

// likeEscape escapes SQL LIKE wildcards with a backslash.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
