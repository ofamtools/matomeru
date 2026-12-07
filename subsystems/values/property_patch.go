package values

import "maps"

// PropertyPatch is one record's property updates in a batch.
type PropertyPatch struct {
	ref    Ref
	fields Map
}

func NewPropertyPatch(ref Ref, fields Map) PropertyPatch {
	return PropertyPatch{ref: ref, fields: maps.Clone(fields)}
}

func (p PropertyPatch) Ref() Ref    { return p.ref }
func (p PropertyPatch) Fields() Map { return maps.Clone(p.fields) }
