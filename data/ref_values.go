package data

import (
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// ValueRefs returns the records a value of field spec names: a reference
// ({kind, id}), or, in a field that names records (type "ref" or refKinds),
// "kind:id" text, a bare id when refKinds names one noun, or a list of any
// of these. A value that names no record gives none. It is how every surface
// finds the refs it must label, from the schema alone.
func ValueRefs(spec FieldSpec, v any) []core.Ref {
	if ref, ok := AsRef(v); ok {
		return []core.Ref{ref}
	}
	if spec.Type != core.ParamRef && len(spec.RefKinds) == 0 {
		return nil
	}
	var out []core.Ref
	for _, e := range valueItems(v) {
		if ref, ok := itemRef(spec, e); ok {
			out = append(out, ref)
		}
	}
	return out
}

// valueItems is a value as a list: a list's items, else the value alone.
func valueItems(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	}
	return []any{v}
}

// itemRef reads one item of a value of spec as a reference: {kind, id},
// "kind:id" (a kind spec allows), or a bare id of spec's one kind.
func itemRef(spec FieldSpec, e any) (core.Ref, bool) {
	if ref, ok := AsRef(e); ok {
		return ref, true
	}
	s, _ := e.(string)
	if s = strings.TrimSpace(s); s == "" {
		return core.Ref{}, false
	}
	if ref, ok := kindIDText(spec, s); ok {
		return ref, true
	}
	if len(spec.RefKinds) == 1 {
		return core.Ref{Kind: spec.RefKinds[0], ID: s}, true
	}
	return core.Ref{}, false
}

// kindIDText reads "kind:id" text as a reference of a kind spec allows.
func kindIDText(spec FieldSpec, s string) (core.Ref, bool) {
	kind, id, ok := strings.Cut(s, ":")
	if !ok || kind == "" || id == "" {
		return core.Ref{}, false
	}
	if spec.Type != core.ParamRef && !slices.Contains(spec.RefKinds, kind) {
		return core.Ref{}, false
	}
	return core.Ref{Kind: kind, ID: id}, true
}

// RecordRefs lists every ref rec's fields hold (ValueRefs of each, by its
// spec in schema; an undeclared field by its value alone).
func RecordRefs(schema Schema, rec Record) []core.Ref {
	var out []core.Ref
	for name, v := range rec.MergedFields() {
		spec, _ := schema.Field(name)
		out = append(out, ValueRefs(spec, v)...)
	}
	return out
}

// JoinLabels joins the labels of refs, in order, as one value's text.
func JoinLabels(refs []core.Ref, label func(core.Ref) string) string {
	parts := make([]string, len(refs))
	for i, r := range refs {
		parts[i] = label(r)
	}
	return strings.Join(parts, ", ")
}
