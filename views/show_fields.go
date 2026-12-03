package views

import (
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
)

// ShowPropRow is one row of the record page's Props: a property of the
// record, or a flattened part of an object field ("env.FOO").
type ShowPropRow struct {
	// Name is the row's name: the property, or "field.key" for a part of
	// an object field.
	Name string
	// Field is the property the row belongs to.
	Field string
	Label string
	Value any
	Has   bool // the row holds a value
	Spec  data.FieldSpec
}

// ShowPropRows lists the record page's Props rows in the noun's field order:
// the declared fields, the undeclared ones, then the properties every
// record has (data.UniversalFields); object fields are flattened into one
// row per key. Every property is a row of the same kind. Without
// opts.ShowEmptyFields, rows that hold no value are left out.
func ShowPropRows(snap data.ShowSnapshot, opts ShowOptions, omitted map[string]bool) []ShowPropRow {
	schema, merged := snap.Schema, snap.Record.MergedFields()
	universal := map[string]data.FieldSpec{}
	for _, f := range snap.UniversalSpecs() {
		universal[f.Name] = f
	}
	// A universal property the record has a field of its own named like
	// (a database row's "id" column) is listed under its full key, "*.id".
	values := snap.UniversalValues()
	var shared []string
	for _, f := range snap.UniversalSpecs() {
		key := f.Name
		if _, own := merged[key]; own {
			delete(universal, key)
			key = data.PropertyKey(schema.Kind, key)
			universal[key] = f
		}
		shared = append(shared, key)
		values[key] = values[f.Name]
	}
	names := schema.OrderFieldNames(showPropNames(schema, merged, shared))
	for _, key := range shared {
		merged[key] = values[key]
	}
	var out []ShowPropRow
	names = data.GroupFieldNames(names, opts.FieldGroups, func(name string) string {
		if spec, ok := universal[name]; ok {
			return data.FieldGroupOf(name, spec, merged[name])
		}
		return schema.FieldGroup(name, merged[name])
	})
	for _, name := range names {
		spec, declared := universal[name]
		if !declared {
			spec, _ = schema.Field(name)
		}
		if omitted[name] || (spec.Bookkeeping && !opts.ShowMetadata) {
			continue
		}
		v, has := merged[name]
		out = append(out, fieldRows(schema, spec, name, v, has, opts)...)
	}
	return out
}

// showPropNames is the declared fields in schema order, then the record's
// other fields sorted, then the universal properties in their order; each
// name once.
func showPropNames(schema data.Schema, merged map[string]any, universal []string) []string {
	names := make([]string, 0, len(merged)+len(schema.Fields))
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
	for _, name := range universal {
		if !slices.Contains(names, name) {
			names = append(names, name)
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

// shownValue is a property's value as the record page writes it: a time
// (showFormat "time") in local time, anything else as its text.
func shownValue(spec data.FieldSpec, v any) string {
	raw := data.Text(v)
	if spec.ShowFormat != data.ShowFormatTime || raw == "" {
		return raw
	}
	at, err := data.ParseTime(raw)
	if err != nil {
		return raw
	}
	return at.Local().Format(timeLayout)
}
