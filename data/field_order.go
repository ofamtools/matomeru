package data

import "slices"

// EffectiveFieldOrder is the order the noun's fields are shown in: the
// user's override when set, else the noun file's fieldOrder.
func (s Schema) EffectiveFieldOrder() []string {
	if len(s.UserFieldOrder) > 0 {
		return s.UserFieldOrder
	}
	return s.FieldOrder
}

// OrderFieldNames returns names in the schema's field order: the names the
// order lists first, in its order, then the rest in their given order. It
// never drops or adds a name.
func (s Schema) OrderFieldNames(names []string) []string {
	order := s.EffectiveFieldOrder()
	if len(order) == 0 {
		return slices.Clone(names)
	}
	out := make([]string, 0, len(names))
	for _, name := range order {
		if slices.Contains(names, name) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, name := range names {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}
