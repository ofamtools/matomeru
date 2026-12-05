package data

import (
	"errors"
	"fmt"
	"strings"

	"ofam.dev/ochazuke/core"
)

// ExistsError is a create of an identity a record already has: Ref names
// that record, so a caller can open it. It matches ErrExists.
type ExistsError struct{ Ref core.Ref }

func (e ExistsError) Error() string { return fmt.Sprintf("%v: %s", ErrExists, RefText(e.Ref)) }

// Is makes errors.Is(err, ErrExists) hold.
func (e ExistsError) Is(target error) bool { return target == ErrExists }

// NormalizeID is the rule an ID named by a schema's IDField follows (a
// noun's kind): surrounding space trimmed, lower case, every run of
// characters other than a-z, 0-9, '.', '_' and '-' turned into one '-', and
// leading or trailing '-' and '.' dropped. "My Gizmo" becomes "my-gizmo";
// "user.gizmo" stays.
func NormalizeID(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-.")
}

// newRecordRef is the ref a create gives its record: the ID it names, else
// the normalized first value of its schema's IDFields, else a new random ID.
// For a kind with IDFields, an ID a record its source serves already has
// is an ExistsError. It runs before the write opens: reading a source may
// build what serves it (the CLI's headless app), which writes too.
func (s *Store) newRecordRef(in CreateInput) (core.Ref, error) {
	ref := core.Ref{Kind: in.Kind, ID: in.ID}
	schema, _ := s.reg.Get(in.Kind)
	for _, field := range schema.IDFields {
		if ref.ID != "" {
			break
		}
		ref.ID = NormalizeID(Text(in.Fields[field]))
	}
	if ref.ID == "" {
		return core.Ref{Kind: in.Kind, ID: newID()}, nil
	}
	if len(schema.IDFields) == 0 {
		return ref, nil
	}
	if _, served := s.servedRaw(ref); served {
		return ref, ExistsError{Ref: ref}
	}
	return ref, nil
}

// claimID prepares a create of ref for a kind whose schema names IDFields:
// the first of them takes the record's ID, and an ID the store or the
// kind's source already has is an ExistsError, so nothing is overwritten.
func (t *txn) claimID(ref core.Ref, in *CreateInput) error {
	schema, ok := t.s.reg.Get(ref.Kind)
	if !ok || len(schema.IDFields) == 0 {
		return nil
	}
	fields := make(map[string]any, len(in.Fields)+1)
	for k, v := range in.Fields {
		fields[k] = v
	}
	fields[schema.IDFields[0]] = ref.ID
	in.Fields = fields
	if _, err := t.s.loadRecord(t.tx, ref); err == nil {
		return ExistsError{Ref: ref}
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	if w := t.s.writerFor(ref.Kind); w != nil {
		if _, _, served, err := w.Current(ref.Kind, ref.ID); err != nil {
			return err
		} else if served {
			return ExistsError{Ref: ref}
		}
	}
	return nil
}
