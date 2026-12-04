package data

import (
	"slices"
	"testing"
)

// A field's enumFrom joins its source's values to its declared choices:
// for registered fields, fields an overlay adds later, and again when the
// source changes (a dropped value goes; the declared ones stay).
func TestEnumFromSource(t *testing.T) {
	reg := NewRegistry()
	reg.Register(Schema{Kind: "thing", Fields: []FieldSpec{{Name: "shape", Type: "string", Enum: []string{"round"}, EnumFrom: "shapes"}}})
	reg.SetEnumSource("shapes", []string{"square", "round"})
	choices := func(kind, field string) []string {
		s, _ := reg.Get(kind)
		f, _ := s.Field(field)
		return f.Enum
	}
	if got := choices("thing", "shape"); !slices.Equal(got, []string{"round", "square"}) {
		t.Fatalf("choices %v", got)
	}
	overlay := SchemaOverlay{Extend: map[string][]FieldSpec{"thing": {{Name: "edge", Type: "string", EnumFrom: "shapes"}}}}
	if err := ApplySchemaOverlay(reg, overlay); err != nil {
		t.Fatal(err)
	}
	if got := choices("thing", "edge"); !slices.Equal(got, []string{"square", "round"}) {
		t.Fatalf("overlay field choices %v", got)
	}
	reg.SetEnumSource("shapes", []string{"star"})
	if got := choices("thing", "shape"); !slices.Equal(got, []string{"round", "star"}) {
		t.Fatalf("after change %v", got)
	}
}
