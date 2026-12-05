package data

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// SchemaOverlay adds nouns, changes keys of registered nouns (Override),
// extends the fields of registered nouns and overrides a noun's field order
// (Schema.UserFieldOrder).
type SchemaOverlay struct {
	Nouns []Schema
	// Override holds, by kind, keys of a registered noun (built in or an
	// extension's) the user changed, spelled as a noun file spells them:
	// each replaces the noun's own key. It applies before Extend.
	Override   map[string]map[string]any
	Extend     map[string][]FieldSpec
	FieldOrder map[string][]string
}

// ApplySchemaOverlay applies an additive overlay in one registry update.
func ApplySchemaOverlay(reg *Registry, overlay SchemaOverlay) error {
	return NewSchemaOverlayLayer(reg).Replace(overlay, nil)
}

// SchemaOverlayLayer tracks which definitions an overlay owns so it can be
// replaced or removed while keeping other registrations in the same registry.
type SchemaOverlayLayer struct {
	reg     *Registry
	current SchemaOverlay
	bases   map[string]Schema // each overridden noun as it was before Override
}

func NewSchemaOverlayLayer(reg *Registry) *SchemaOverlayLayer {
	return &SchemaOverlayLayer{reg: reg}
}

// Registry is the registry the layer changes.
func (l *SchemaOverlayLayer) Registry() *Registry { return l.reg }

// Attached returns the value kept on the registry under key, made by mk the
// first time key is asked for: what keeps the registry in step with a file
// (the schemas.json source) lives as long as the registry and is shared by
// everyone who asks.
func (r *Registry) Attached(key any, mk func() any) any {
	r.attachMu.Lock()
	defer r.attachMu.Unlock()
	if v, ok := r.attached[key]; ok {
		return v
	}
	if r.attached == nil {
		r.attached = map[any]any{}
	}
	v := mk()
	r.attached[key] = v
	return v
}

// Base returns the noun kind as the registry had it before the layer laid
// its override and extend keys over it: a built-in (or an extension's)
// definition. A noun the layer adds itself, or one the registry does not
// have, has none.
func (l *SchemaOverlayLayer) Base(kind string) (Schema, bool) {
	r := l.reg
	r.mu.RLock()
	defer r.mu.RUnlock()
	if slices.ContainsFunc(l.current.Nouns, func(s Schema) bool { return s.Kind == kind }) {
		return Schema{}, false
	}
	if b, ok := l.bases[kind]; ok {
		return b, true
	}
	s, ok := r.byKey[kind]
	if !ok {
		return Schema{}, false
	}
	if extra := len(l.current.Extend[kind]); extra > 0 && extra <= len(s.Fields) {
		s.Fields = slices.Clone(s.Fields[:len(s.Fields)-extra])
	}
	return s, true
}

// Replace validates the complete update before calling persist. Readers then
// see the new registry in one step. If persist fails, they keep the old one.
func (l *SchemaOverlayLayer) Replace(next SchemaOverlay, persist func() error) error {
	r := l.reg
	r.mu.Lock()
	defer r.mu.Unlock()

	staged := &Registry{byKey: maps.Clone(r.byKey), order: slices.Clone(r.order), enums: r.enums}
	staged.removeSchemaOverlay(l.current)
	for kind, base := range l.bases {
		if _, ok := staged.byKey[kind]; ok {
			staged.byKey[kind] = base
		}
	}
	bases, err := staged.addSchemaOverlay(next)
	if err != nil {
		return err
	}
	if persist != nil {
		if err := persist(); err != nil {
			return err
		}
	}
	r.byKey, r.order = staged.byKey, staged.order
	r.rev++
	l.current, l.bases = next, bases
	return nil
}

// overrideSchema is base with each key of keys replacing base's own, through
// the noun file's JSON spelling; the kind stays base's.
func overrideSchema(base Schema, keys map[string]any) (Schema, error) {
	raw, err := json.Marshal(base)
	if err != nil {
		return Schema{}, err
	}
	merged := map[string]any{}
	if err := json.Unmarshal(raw, &merged); err != nil {
		return Schema{}, err
	}
	maps.Copy(merged, keys)
	if raw, err = json.Marshal(merged); err != nil {
		return Schema{}, err
	}
	var out Schema
	if err := json.Unmarshal(raw, &out); err != nil {
		return Schema{}, fmt.Errorf("noun %q: %w", base.Kind, err)
	}
	out.Kind = base.Kind
	if problems := ValidateSchema(out); len(problems) > 0 {
		return Schema{}, fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return out, nil
}

func (r *Registry) removeSchemaOverlay(overlay SchemaOverlay) {
	for kind := range overlay.FieldOrder {
		if schema, ok := r.byKey[kind]; ok {
			schema.UserFieldOrder = nil
			r.byKey[kind] = schema
		}
	}
	for kind, fields := range overlay.Extend {
		if schema, ok := r.byKey[kind]; ok {
			schema.Fields = slices.DeleteFunc(slices.Clone(schema.Fields), func(f FieldSpec) bool {
				return slices.ContainsFunc(fields, func(added FieldSpec) bool { return added.Name == f.Name })
			})
			r.byKey[kind] = schema
		}
	}
	for _, schema := range overlay.Nouns {
		delete(r.byKey, schema.Kind)
		r.order = slices.DeleteFunc(r.order, func(kind string) bool { return kind == schema.Kind })
	}
}

// addSchemaOverlay applies overlay and returns each overridden noun as it was
// before (the layer restores it when the overlay is replaced).
func (r *Registry) addSchemaOverlay(overlay SchemaOverlay) (map[string]Schema, error) {
	for _, schema := range overlay.Nouns {
		if strings.TrimSpace(schema.Kind) == "" {
			return nil, fmt.Errorf("custom noun kind is empty")
		}
		if _, exists := r.byKey[schema.Kind]; exists {
			return nil, fmt.Errorf("noun %q is already registered", schema.Kind)
		}
		compiled, err := appendSchemaFields(Schema{Kind: schema.Kind}, schema.Fields)
		if err != nil {
			return nil, err
		}
		schema.Fields = compiled.Fields
		r.byKey[schema.Kind] = r.enums.fill(schema, true)
		r.order = append(r.order, schema.Kind)
	}
	bases, err := r.applyOverrides(overlay.Override)
	if err != nil {
		return nil, err
	}
	for _, kind := range slices.Sorted(maps.Keys(overlay.Extend)) {
		schema, exists := r.byKey[kind]
		if !exists {
			return nil, fmt.Errorf("cannot extend unregistered noun %q", kind)
		}
		extended, err := appendSchemaFields(schema, overlay.Extend[kind])
		if err != nil {
			return nil, err
		}
		r.byKey[kind] = r.enums.fill(extended, false)
	}
	for _, kind := range slices.Sorted(maps.Keys(overlay.FieldOrder)) {
		schema, exists := r.byKey[kind]
		if !exists {
			return nil, fmt.Errorf("cannot order the fields of unregistered noun %q", kind)
		}
		schema.UserFieldOrder = slices.Clone(overlay.FieldOrder[kind])
		r.byKey[kind] = schema
	}
	return bases, nil
}

// applyOverrides lays each noun's override keys over it and returns each
// noun as it was before.
func (r *Registry) applyOverrides(overrides map[string]map[string]any) (map[string]Schema, error) {
	bases := make(map[string]Schema, len(overrides))
	for _, kind := range slices.Sorted(maps.Keys(overrides)) {
		base, exists := r.byKey[kind]
		if !exists {
			return nil, fmt.Errorf("cannot override unregistered noun %q", kind)
		}
		changed, err := overrideSchema(base, overrides[kind])
		if err != nil {
			return nil, err
		}
		bases[kind] = base
		_, fieldsChanged := overrides[kind]["fields"]
		r.byKey[kind] = r.enums.fill(changed, fieldsChanged)
	}
	return bases, nil
}

func appendSchemaFields(schema Schema, fields []FieldSpec) (Schema, error) {
	names := make(map[string]bool, len(schema.Fields)+len(fields))
	for _, f := range schema.Fields {
		names[f.Name] = true
	}
	for _, col := range schema.AllStatusColumns() {
		names[col.Name] = true
	}
	for _, rel := range schema.FormRelations() {
		names[rel.FormField] = true
	}
	for _, f := range fields {
		if strings.TrimSpace(f.Name) == "" {
			return Schema{}, fmt.Errorf("noun %q has an empty field name", schema.Kind)
		}
		if names[f.Name] {
			return Schema{}, fmt.Errorf("noun %q already has field %q", schema.Kind, f.Name)
		}
		names[f.Name] = true
	}
	schema.Fields = append(slices.Clone(schema.Fields), fields...)
	return schema, nil
}
