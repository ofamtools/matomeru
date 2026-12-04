package data

import "slices"

// enumSources are the named value lists fields join through enumFrom: a
// field's choices are its declared enum followed by its source's values
// (each once). The declared lists are kept so a source can change.
type enumSources struct {
	values   map[string][]string
	declared map[string][]string // "kind.field" -> the enum the schema declared
}

// SetEnumSource sets the values of the enum source name: every registered
// field (and every field registered later) whose enumFrom names it offers
// its declared enum followed by these values.
func (r *Registry) SetEnumSource(name string, values []string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.enums.values == nil {
		r.enums.values = map[string][]string{}
	}
	if slices.Equal(r.enums.values[name], values) {
		return
	}
	r.enums.values[name] = slices.Clone(values)
	for kind, s := range r.byKey {
		r.byKey[kind] = r.enums.fill(s, false)
	}
	r.rev++
}

// EnumSource is the values of the enum source name.
func (r *Registry) EnumSource(name string) []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.enums.values[name])
}

// fill gives s's enumFrom fields their source's values; fresh means s was
// just registered, so its enums are the declared ones. The caller holds
// the registry's lock.
func (e *enumSources) fill(s Schema, fresh bool) Schema {
	if len(e.values) == 0 {
		return s
	}
	var fields []FieldSpec
	for i, f := range s.Fields {
		vals, ok := e.values[f.EnumFrom]
		if f.EnumFrom == "" || !ok {
			continue
		}
		if fields == nil {
			fields = slices.Clone(s.Fields)
		}
		fields[i].Enum = joinValues(e.declaredEnum(s.Kind, f, fresh), vals)
	}
	if fields != nil {
		s.Fields = fields
	}
	return s
}

// declaredEnum is the enum f's schema declared: f's own when fresh (or
// first seen), else the one kept from then.
func (e *enumSources) declaredEnum(kind string, f FieldSpec, fresh bool) []string {
	if e.declared == nil {
		e.declared = map[string][]string{}
	}
	key := kind + "." + f.Name
	base, seen := e.declared[key]
	if fresh || !seen {
		base = slices.Clone(f.Enum)
		e.declared[key] = base
	}
	return base
}

// joinValues is base followed by each value of vals it lacks.
func joinValues(base, vals []string) []string {
	out := slices.Clone(base)
	for _, v := range vals {
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
