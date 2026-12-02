package views

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
)

// The record columns every record has, whatever its noun: the store's own
// columns (data/store.go) and the workspace statuses kept as relations.
const (
	ColID              = "id"
	ColKind            = "kind"
	ColCreatedAt       = "createdAt"
	ColUpdatedAt       = "updatedAt"
	ColArchivedAt      = "archivedAt"
	ColChangeSetNumber = "changeSetNumber"
	ColReadOnly        = "readOnly"
)

// RecordColumns lists the record columns in their default order.
var RecordColumns = []string{
	ColID, ColKind, data.ColStarStatus, data.ColArchiveStatus, data.ColSnoozedUntil,
	data.ColPinStatus, data.ColMarkStatus, ColCreatedAt, ColUpdatedAt, ColArchivedAt,
	ColChangeSetNumber, ColReadOnly,
}

var recordColumnTitles = map[string]string{
	ColID: "ID", ColKind: "Kind", data.ColStarStatus: "Star", data.ColArchiveStatus: "Archive",
	data.ColSnoozedUntil: "Snoozed until", data.ColPinStatus: "Pin", data.ColMarkStatus: "Mark",
	ColCreatedAt: "Created", ColUpdatedAt: "Updated", ColArchivedAt: "Archived at",
	ColChangeSetNumber: "Revision", ColReadOnly: "Read-only",
}

// ShowPropRow is one row of the record page's Props: a field, a flattened
// part of an object field ("env.FOO"), or a record column.
type ShowPropRow struct {
	// Name is the row's name: the field, "field.key" for a part of an
	// object field, or the record column.
	Name string
	// Field is the field (or record column) the row belongs to.
	Field  string
	Label  string
	Value  any
	Has    bool // the row holds a value
	Column bool // a record column, not one of the noun's fields
	Spec   data.FieldSpec
}

// ShowPropRows lists the record page's Props rows in the noun's field order:
// the declared fields, the undeclared ones, and with opts.ShowEmptyFields
// every record column; object fields are flattened into one row per key.
// Without opts.ShowEmptyFields, rows that hold no value are left out.
func ShowPropRows(snap data.ShowSnapshot, opts ShowOptions, omitted map[string]bool) []ShowPropRow {
	schema, merged := snap.Schema, snap.Record.MergedFields()
	columns := map[string]any{}
	if opts.ShowEmptyFields {
		columns = recordColumnValues(snap)
	}
	var out []ShowPropRow
	for _, name := range schema.OrderFieldNames(showPropNames(schema, merged, opts.ShowEmptyFields)) {
		if omitted[name] {
			continue
		}
		v, has := merged[name]
		spec, declared := schema.Field(name)
		if cv, isCol := columns[name]; isCol {
			// A field of the same name (a legacy "id") still gets its own row.
			out = append(out, ShowPropRow{Name: name, Field: name, Label: recordColumnTitles[name], Value: cv, Has: cv != nil, Column: true})
			if !has && !declared {
				continue
			}
		}
		out = append(out, fieldRows(schema, spec, name, v, has, opts)...)
	}
	return out
}

// showPropNames is the declared fields in schema order, then the record's
// undeclared fields sorted, then (with columns) the record columns.
func showPropNames(schema data.Schema, merged map[string]any, columns bool) []string {
	names := make([]string, 0, len(schema.Fields)+len(merged)+len(RecordColumns))
	for _, f := range schema.Fields {
		names = append(names, f.Name)
	}
	var extra []string
	for name := range merged {
		if !slices.Contains(names, name) {
			extra = append(extra, name)
		}
	}
	slices.Sort(extra)
	names = append(names, extra...)
	if columns {
		for _, col := range RecordColumns {
			if !slices.Contains(names, col) {
				names = append(names, col)
			}
		}
	}
	return names
}

// fieldRows is a field's rows: one per key of an object, else one, left
// out when it holds nothing and empty fields are not shown.
func fieldRows(schema data.Schema, spec data.FieldSpec, name string, v any, has bool, opts ShowOptions) []ShowPropRow {
	if obj, isObj := flattenable(v); isObj {
		return flattenObjectRows(schema, spec, name, name, obj, opts)
	}
	row := ShowPropRow{Name: name, Field: name, Label: fieldTitle(schema, name), Value: v, Has: has && hasValue(v), Spec: spec}
	if !row.Has && !opts.ShowEmptyFields {
		return nil
	}
	return []ShowPropRow{row}
}

// flattenObjectRows is one row per key of an object field, nested objects
// as "field.key.sub", in key order.
func flattenObjectRows(schema data.Schema, spec data.FieldSpec, field, prefix string, obj map[string]any, opts ShowOptions) []ShowPropRow {
	var out []ShowPropRow
	for _, key := range slices.Sorted(maps.Keys(obj)) {
		name := prefix + "." + key
		v := obj[key]
		if sub, isObj := flattenable(v); isObj {
			out = append(out, flattenObjectRows(schema, spec, field, name, sub, opts)...)
			continue
		}
		row := ShowPropRow{Name: name, Field: field, Label: fieldTitle(schema, field) + "." + key, Value: v, Has: hasValue(v), Spec: spec}
		if prefix != field {
			row.Label = fieldTitle(schema, field) + strings.TrimPrefix(name, field)
		}
		if row.Has || opts.ShowEmptyFields {
			out = append(out, row)
		}
	}
	return out
}

// flattenable is v as an object to flatten into rows: a non-empty object
// that is not a reference.
func flattenable(v any) (map[string]any, bool) {
	obj, isObj := v.(map[string]any)
	if !isObj || len(obj) == 0 {
		return nil, false
	}
	if _, isRef := data.AsRef(obj); isRef {
		return nil, false
	}
	return obj, true
}

// hasValue reports whether v is a value a row shows: not nil, not blank
// text, not an empty list or object.
func hasValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case map[string]any:
		if _, isRef := data.AsRef(x); isRef {
			return true
		}
		return len(x) > 0
	case []any:
		return len(x) > 0
	}
	return strings.TrimSpace(data.Text(v)) != ""
}

// recordColumnValues is the value of each record column; nil when unset.
func recordColumnValues(snap data.ShowSnapshot) map[string]any {
	rec := snap.Record
	when := func(t time.Time) any {
		if t.IsZero() {
			return nil
		}
		return t.Local().Format(timeLayout)
	}
	whenPtr := func(t *time.Time) any {
		if t == nil {
			return nil
		}
		return when(*t)
	}
	flag := func(on bool, label string) any {
		if !on {
			return nil
		}
		return label
	}
	var readOnly any
	if len(rec.ReadOnly) > 0 {
		readOnly = strings.Join(slices.Sorted(maps.Keys(rec.ReadOnly)), ", ")
	}
	var revision any
	if rec.ChangeSetNumber > 0 {
		revision = fmt.Sprintf("%d", rec.ChangeSetNumber)
	}
	return map[string]any{
		ColID:                 rec.ID,
		ColKind:               rec.Kind,
		data.ColStarStatus:    flag(rec.IsStarred(), rec.StarStatus),
		data.ColArchiveStatus: emptyToNil(rec.ArchiveStatus),
		data.ColSnoozedUntil:  whenPtr(rec.SnoozedUntil),
		data.ColPinStatus:     flag(snap.Pinned, "pinned"),
		data.ColMarkStatus:    flag(snap.Marked, "marked"),
		ColCreatedAt:          when(rec.CreatedAt),
		ColUpdatedAt:          when(rec.UpdatedAt),
		ColArchivedAt:         whenPtr(rec.ArchivedAt),
		ColChangeSetNumber:    revision,
		ColReadOnly:           readOnly,
	}
}

func emptyToNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}
