package data

import (
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"ofam.dev/ochazuke/core"
)

// ErrEmptyID reports a write that would leave a record without an ID or a
// kind.
var ErrEmptyID = errors.New("data: a record needs an id and a kind")

// ApplyProps is the one write boundary of a record's properties: changes
// maps property names to their new values (nil clears one), whatever the
// store keeps each in. In one change set, undone by one undo:
//
//   - recordKind retypes the record and id re-keys it (txn.move): relations,
//     references held by other records and the history index follow. It
//     fails only when another record already has the new identity
//     (ErrExists) or the new ID or kind is empty (ErrEmptyID).
//   - a universal property kept in a column (starStatus, archiveStatus,
//     archivedAt, snoozedUntil, createdAt, updatedAt, changeSetNumber) is
//     written to its column.
//   - pinStatus and markStatus relate or unrelate the record from the
//     workspace.
//   - every other name is a field of the record.
//
// The returned record is the record under its new identity. Patch, the
// edit and create forms, in-place edits, `mtm <noun> set` and MCP data.patch
// all write through it.
func (s *Store) ApplyProps(ref core.Ref, changes map[string]any, actor core.Actor) (*Record, *ChangeSet, error) {
	return s.Patch(PatchInput{Ref: ref, Fields: changes}, actor)
}

// patch is applyProps for a caller that does not change the identity.
func (t *txn) patch(in PatchInput) error {
	_, err := t.applyProps(in)
	return err
}

// applyProps applies one PatchInput inside the transaction (ApplyProps):
// the IfRevision check, the identity change, then each property where the
// store keeps it. It returns the record's identity after the write.
func (t *txn) applyProps(in PatchInput) (core.Ref, error) {
	ref := in.Ref
	if err := t.shadowServed(ref); err != nil {
		return ref, err
	}
	rec, err := t.s.loadRecord(t.tx, ref)
	if err != nil {
		return ref, err
	}
	keys := in.keys()
	if in.IfRevision > 0 && in.IfRevision != rec.ChangeSetNumber {
		t.conflict(Conflict{Kind: ConflictRevision, Ref: ref, Fields: keys, IfRevision: in.IfRevision, Revision: rec.ChangeSetNumber,
			Message: fmt.Sprintf("written over revision %d; the writer had seen revision %d", rec.ChangeSetNumber, in.IfRevision)})
	}
	own := rec.MergedFields()
	fields := make(map[string]any, len(in.Fields))
	for k, v := range in.Fields {
		// A universal property is kept under its full key from here on.
		if bare, universal := universalKey(k, func(name string) bool { _, has := own[name]; return has }); universal {
			k = universalPrefix + bare
		}
		fields[k] = v
	}
	in.Fields = fields
	keys = in.keys()
	to, err := identityTarget(ref, in.Fields)
	if err != nil {
		return ref, err
	}
	if to != ref {
		if err := t.move(ref, to, &RetypeResult{From: ref, To: to}); err != nil {
			return ref, err
		}
		ref = to
	}
	for _, k := range keys {
		if err := t.setProp(ref, rec.SourceOwned[k], k, in.Fields[k]); err != nil {
			return ref, err
		}
	}
	return ref, t.deriveLinks(ref, keys)
}

// identityTarget is the identity changes gives the record at ref: its
// recordKind and id, when changes holds them.
func identityTarget(ref core.Ref, changes map[string]any) (core.Ref, error) {
	to := ref
	if v, ok := changes[universalPrefix+ColRecordKind]; ok {
		to.Kind = strings.TrimSpace(Text(v))
	}
	if v, ok := changes[universalPrefix+ColID]; ok {
		to.ID = strings.TrimSpace(Text(v))
	}
	if to.Kind == "" || to.ID == "" {
		return ref, fmt.Errorf("%w: %s", ErrEmptyID, RefText(ref))
	}
	return to, nil
}

// setProp writes one property of the record at ref where the store keeps
// it. The identity (id, recordKind) is applyProps' own; local says the
// field is laid over its source value as a local override.
func (t *txn) setProp(ref core.Ref, local bool, name string, value any) error {
	nv, err := t.value(value)
	if err != nil {
		return fmt.Errorf("field %q: %w", name, err)
	}
	name, universal := strings.CutPrefix(name, universalPrefix)
	ch := FieldChange{Ref: ref, Op: OpField, Field: name, New: nv, HasNew: nv != nil}
	f, _ := universalFieldNamed(name)
	switch {
	case universal && (name == ColID || name == ColRecordKind):
		return nil
	case universal && f.Relation != "":
		return t.setWorkspaceStatus(ref, f, nv)
	case universal:
		ch.Op = OpStatus
	case local:
		ch.Op = OpLocal
	}
	return t.applyRouted(ch)
}

// setWorkspaceStatus turns the universal property f, kept as a relation
// from the workspace, on or off for ref.
func (t *txn) setWorkspaceStatus(ref core.Ref, f universalField, value any) error {
	on := value == true || (f.Style != nil && Text(value) == f.Style.On)
	rel, err := findRelation(t.tx, WorkspaceRef, f.Relation, ref)
	if err != nil || on == (rel != nil) {
		return err
	}
	if on {
		return t.apply(FieldChange{Ref: WorkspaceRef, Op: OpRelate, New: Relation{From: WorkspaceRef, Kind: f.Relation, To: ref}})
	}
	return t.apply(FieldChange{Ref: WorkspaceRef, Op: OpUnrelate, Old: *rel})
}

// splitUniversal takes the universal properties out of a create's fields:
// the identity moves into the input's Kind and ID, the rest is returned to
// be written once the record exists. A blank one is left at its default. A
// field the record's source owns keeps its name (universalKey).
func splitUniversal(in CreateInput) (CreateInput, map[string]any) {
	fields, universal := map[string]any{}, map[string]any{}
	for k, v := range in.Fields {
		k, isUniversal := universalKey(k, func(name string) bool { return in.SourceOwned[name] })
		switch {
		case !isUniversal:
			fields[k] = v
		case strings.TrimSpace(Text(v)) == "":
		case k == ColID:
			in.ID = strings.TrimSpace(Text(v))
		case k == ColRecordKind:
			in.Kind = strings.TrimSpace(Text(v))
		default:
			universal[k] = v
		}
	}
	in.Fields = fields
	return in, universal
}

// applyUniversal writes the universal properties a create carried.
func (t *txn) applyUniversal(ref core.Ref, universal map[string]any) error {
	in := PatchInput{Fields: universal}
	for _, k := range in.keys() {
		if err := t.setProp(ref, false, universalPrefix+k, universal[k]); err != nil {
			return err
		}
	}
	return nil
}

// readColumn reads the universal property ch names from its column of rec
// and puts ch.New in the column's stored form: a status's text (its default
// when cleared), a time as RFC 3339 text, the revision as a number.
func (t *txn) readColumn(rec *Record, ch *FieldChange) (cur any, had bool, err error) {
	f, ok := universalFieldNamed(ch.Field)
	if !ok || f.Column == "" || f.Name == ColID || f.Name == ColRecordKind {
		return nil, false, fmt.Errorf("data: %q is not a universal status column", ch.Field)
	}
	cur, had = UniversalValues(*rec, nil)[f.Name], true
	text := strings.TrimSpace(Text(ch.New))
	switch {
	case f.isTime():
		if had = Text(cur) != ""; !had {
			cur = nil
		}
		return cur, had, f.storeTime(ch, text)
	case f.Type == core.ParamInt:
		n, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, false, fmt.Errorf("data: %s must be a number: %w", f.Name, err)
		}
		ch.New, ch.HasNew = int64(n), true
	default:
		if text == "" {
			text = Text(f.Default)
		}
		ch.New, ch.HasNew = text, true
	}
	return cur, had, nil
}

// storeTime puts the time text names in ch.New as TimeFormat text; a blank
// clears the property, which one that is always set refuses.
func (f universalField) storeTime(ch *FieldChange, text string) error {
	if ch.HasNew = ch.New != nil && text != ""; !ch.HasNew {
		if f.NotNull {
			return fmt.Errorf("data: %s must be a time like %s", f.Name, time.RFC3339)
		}
		return nil
	}
	at, err := ParseTime(text)
	if err != nil {
		return fmt.Errorf("data: %s must be a time like %s: %w", f.Name, TimeFormat, err)
	}
	ch.New = at.Format(TimeFormat)
	return nil
}

// writeColumn writes ch.New (readColumn's stored form) to the column of
// the universal property ch names.
func (t *txn) writeColumn(ch FieldChange) error {
	f, _ := universalFieldNamed(ch.Field)
	var value any = Text(ch.New)
	switch {
	case f.isTime():
		value = nil
		if ch.HasNew {
			at, _ := time.Parse(TimeFormat, Text(ch.New)) // readColumn wrote it
			value = at.UnixNano()
		}
	case f.Type == core.ParamInt:
		value = ch.New
	}
	if f.Name == ColArchiveStatus {
		// The archive status and its time are written together, so they
		// never drift; a write of archivedAt after it sets another time.
		var at any
		if value == ArchiveArchived {
			at = t.now.UnixNano()
		}
		_, err := t.tx.Exec("UPDATE records SET archive_status = ?, archived_at = ? WHERE kind = ? AND id = ?", value, at, ch.Ref.Kind, ch.Ref.ID)
		return err
	}
	if f.Name == ColChangeSetNumber || f.Name == ColUpdatedAt {
		// The caller's own value stays: the write does not stamp it over.
		if t.keptColumns == nil {
			t.keptColumns = map[core.Ref]map[string]bool{}
		}
		t.keptColumns[ch.Ref] = maps.Clone(t.keptColumns[ch.Ref])
		if t.keptColumns[ch.Ref] == nil {
			t.keptColumns[ch.Ref] = map[string]bool{}
		}
		t.keptColumns[ch.Ref][f.Name] = true
	}
	_, err := t.tx.Exec("UPDATE records SET "+f.Column+" = ? WHERE kind = ? AND id = ?", value, ch.Ref.Kind, ch.Ref.ID)
	return err
}
