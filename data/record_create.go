package data

import (
	"fmt"

	"ofam.dev/ochazuke/core"
)

// createRecord creates the record at ref from in's fields; the universal
// properties among them (a star, a pin, a creation time) are written where
// the store keeps them once the record exists.
func (t *txn) createRecord(ref core.Ref, in CreateInput, actor core.Actor) error {
	in, universal := splitUniversal(in)
	fields := map[string]any{}
	for k, v := range in.Fields {
		nv, err := t.value(v)
		if err != nil {
			return fmt.Errorf("field %q: %w", k, err)
		}
		if nv != nil {
			fields[k] = nv
		}
	}
	if schema, ok := t.s.reg.Get(in.Kind); ok {
		for _, f := range schema.Fields {
			if _, set := fields[f.Name]; !set && f.Default != nil {
				fields[f.Name] = f.Default
			}
		}
	}
	t.prepareCreateReadState(ref, actor, in.Fields, fields)
	rec := Record{Kind: ref.Kind, ID: ref.ID, Fields: fields, SourceOwned: in.SourceOwned, CreatedAt: t.now}
	if err := t.apply(FieldChange{Ref: ref, Op: OpCreate, New: rec}); err != nil {
		return err
	}
	if err := t.applyUniversal(ref, universal); err != nil {
		return err
	}
	return t.deriveLinks(ref, nil)
}
