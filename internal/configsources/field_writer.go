package configsources

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"ofam.dev/matomeru/data"
)

// FieldsSourceName is the record source of the field meta-noun
// (data/nouns/field.json): every field of every noun, by <noun>.<field>.
const FieldsSourceName = "registry:fields"

// Fields writes the field records through the noun writer (Nouns): a
// field's edit is its noun's fields list with that one field changed, so
// it lands where the noun's own edits do (schemas.json: the noun's entry
// for a noun of the file, its override for a built-in one), the registry
// follows at once, and the store records and undoes it as any field.
//
// A field's entry (what the user's layer owns) is its definition when it
// differs from the built-in's or the noun has no built-in one. Unsetting a
// key restores the built-in's; a fields list left equal to the built-in's
// is removed from the override, so the built-in noun shows again.
type Fields struct{ Nouns Nouns }

// fieldSpecKeys are the keys of a field definition, as a noun file spells
// them, but its name (the record's id names it).
var fieldSpecKeys = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	t := reflect.TypeFor[data.FieldSpec]()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" && name != "name" {
			out[name] = true
		}
	}
	return out
})

// WritesField reports whether field is a key of a field definition.
func (Fields) WritesField(_, field string) bool { return fieldSpecKeys()[field] }

// ArchiveField keeps archive on the shadow record.
func (Fields) ArchiveField(string) string { return "" }

// fieldLayers are the noun's fields as the registry has them and as its
// built-in definition has them (nil when it has none), as maps.
type fieldLayers struct {
	noun, field string
	cur, base   []map[string]any
	hasBase     bool
}

func (f Fields) layers(id string) (fieldLayers, error) {
	i := strings.LastIndex(id, ".")
	if i <= 0 || i == len(id)-1 {
		return fieldLayers{}, fmt.Errorf("field %q: a field's id is <noun>.<field>", id)
	}
	out := fieldLayers{noun: id[:i], field: id[i+1:]}
	reg := f.Nouns.Source.Registry()
	sc, ok := reg.Get(out.noun)
	if !ok {
		return out, fmt.Errorf("field %q: no noun %q", id, out.noun)
	}
	out.cur = fieldMaps(sc.Fields)
	if base, ok := f.Nouns.Source.Base(out.noun); ok {
		out.base, out.hasBase = fieldMaps(base.Fields), true
	}
	return out, nil
}

func fieldMaps(fields []data.FieldSpec) []map[string]any {
	out := make([]map[string]any, 0, len(fields))
	for _, fs := range fields {
		m := map[string]any{}
		_ = remarshal(fs, &m)
		out = append(out, m)
	}
	return out
}

func specOf(list []map[string]any, name string) (map[string]any, int) {
	i := slices.IndexFunc(list, func(m map[string]any) bool { return m["name"] == name })
	if i < 0 {
		return nil, -1
	}
	return list[i], i
}

// Current serves the field as its noun declares it and owns it when the
// user's layer changed or added it.
func (f Fields) Current(_, id string) (map[string]any, map[string]any, bool, error) {
	l, err := f.layers(id)
	if err != nil {
		return nil, map[string]any{}, false, nil
	}
	spec, _ := specOf(l.cur, l.field)
	if spec == nil {
		return nil, map[string]any{}, false, nil
	}
	served := maps.Clone(spec)
	owned := map[string]any{}
	if base, _ := specOf(l.base, l.field); base == nil || !equalJSON(spec, base) {
		for k, v := range spec {
			if fieldSpecKeys()[k] {
				owned[k] = v
			}
		}
	}
	return served, owned, true, nil
}

// Write sets and removes keys of the field and writes its noun's fields
// list through the noun writer. A field left with no keys of its own is
// the built-in's again, or, with no built-in, removed from the noun.
func (f Fields) Write(kind, id string, set map[string]any, unset []string) error {
	l, err := f.layers(id)
	if err != nil {
		return err
	}
	base, _ := specOf(l.base, l.field)
	spec, at := specOf(l.cur, l.field)
	spec = maps.Clone(spec)
	if spec == nil {
		spec = map[string]any{"name": l.field}
	}
	for _, k := range slices.Sorted(maps.Keys(set)) {
		if fieldSpecKeys()[k] {
			spec[k] = coerce(refID(set[k]), base[k])
		}
	}
	for _, k := range unset {
		if v, ok := base[k]; ok {
			spec[k] = v
		} else {
			delete(spec, k)
		}
	}
	list := slices.Clone(l.cur)
	_, owned, _, _ := f.Current(kind, id)
	removed := len(set) == 0 && len(unset) > 0 && len(owned) > 0 && !slices.ContainsFunc(slices.Collect(maps.Keys(owned)), func(k string) bool { return !slices.Contains(unset, k) })
	switch {
	case removed && base != nil:
		spec = base
	case removed && at >= 0:
		list = slices.Delete(list, at, at+1)
		spec = nil
	}
	if spec != nil {
		if at >= 0 {
			list[at] = spec
		} else {
			list = append(list, spec)
		}
	}
	if l.hasBase && equalJSON(list, l.base) {
		return f.Nouns.Write(kindNoun, l.noun, nil, []string{nounKeyFields})
	}
	return f.Nouns.Write(kindNoun, l.noun, map[string]any{nounKeyFields: list}, nil)
}

// kindNoun is the kind of the noun meta-noun's records.
const kindNoun = "noun"
