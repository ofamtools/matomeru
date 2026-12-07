package values

import (
	"slices"
	"testing"
)

func TestListFieldEditRoundTrip(t *testing.T) {
	field := Field{Kind: FieldList, Value: []any{"alpha", "beta"}}
	value, err := parseFieldText(field, field.DisplayText())
	if err != nil {
		t.Fatal(err)
	}
	got, ok := value.([]string)
	if want := []string{"alpha", "beta"}; !ok || !slices.Equal(got, want) {
		t.Errorf("edited list = %#v, want %v", value, want)
	}
}
