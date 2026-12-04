package data

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
)

// A value typed as text reads as the type it looks like, or as the type
// named; a reference needs the resolver to know the record.
func TestReadPropValue(t *testing.T) {
	known := func(text string) (core.Ref, bool) {
		if text == "task:t1" || text == "t1" {
			return core.Ref{Kind: "task", ID: "t1"}, true
		}
		return core.Ref{}, false
	}
	for _, tc := range []struct {
		raw, typ string
		want     core.ParamType
		value    any
	}{
		{"42", PropTypeAuto, core.ParamInt, int64(42)},
		{"2.5", "", core.ParamFloat, 2.5},
		{"True", PropTypeAuto, core.ParamBool, true},
		{"task:t1", PropTypeAuto, core.ParamRef, core.Ref{Kind: "task", ID: "t1"}},
		{"t1", PropTypeAuto, core.ParamRef, core.Ref{Kind: "task", ID: "t1"}},
		{"note:zz", PropTypeAuto, core.ParamString, "note:zz"},
		{"two words", PropTypeAuto, core.ParamString, "two words"},
		{"42", "string", core.ParamString, "42"},
		{"7", "float", core.ParamFloat, 7.0},
		{"a, b,,c", "list", core.ParamList, []any{"a", "b", "c"}},
	} {
		got, err := ReadPropValue(tc.raw, tc.typ, known)
		if err != nil || got.Type != tc.want {
			t.Errorf("%q as %q: %+v, %v; want type %s", tc.raw, tc.typ, got, err, tc.want)
			continue
		}
		if l, ok := tc.value.([]any); ok {
			if !slices.Equal(got.Value.([]any), l) {
				t.Errorf("%q as list: %v", tc.raw, got.Value)
			}
		} else if got.Value != tc.value {
			t.Errorf("%q as %q: value %#v, want %#v", tc.raw, tc.typ, got.Value, tc.value)
		}
	}
	date, err := ReadPropValue("2026-12-04", PropTypeAuto, nil)
	if err != nil || date.ShowFormat != ShowFormatTime || !strings.HasPrefix(date.Value.(string), "2026-12-04T") {
		t.Fatalf("date: %+v, %v", date, err)
	}
	if _, err := ReadPropValue("soon", "int", nil); err == nil {
		t.Fatal("int accepted soon")
	}
	if _, err := ReadPropValue("nobody", "ref", known); err == nil {
		t.Fatal("ref accepted a value naming no record")
	}
}

// A put keeps the props its items hold, so a reader learns them without
// going through the items.
func TestReadCacheProps(t *testing.T) {
	c := NewReadCache()
	c.Put("k", []Record{{Fields: map[string]any{"title": "a", "empty": ""}}, {Fields: map[string]any{"color": "red", "done": false}}}, 2)
	if got, want := c.Props("k"), []string{"color", "done", "title"}; !slices.Equal(got, want) {
		t.Fatalf("props %v, want %v", got, want)
	}
	if c.Props("none") != nil {
		t.Fatal("a key never put has props")
	}
}
