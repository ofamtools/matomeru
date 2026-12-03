package views

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// ShowPropRows: with empty fields shown, every field (set or not) and every
// universal property is a row, in the noun's field order, and an object field is
// one row per key; without, only what holds a value.
func TestShowPropRowsEmptyColumnsOrderAndObjects(t *testing.T) {
	schema := data.Schema{Kind: "runbook", SummaryField: "title", FieldOrder: []string{"id", "host"},
		Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}, {Name: "notes", Type: core.ParamString}, {Name: "host", Type: core.ParamString}, {Name: "env", Type: core.ParamObject}}}
	rec := data.Record{Kind: "runbook", ID: "rb1", Fields: map[string]any{"title": "Deploy", "host": "edge", "env": map[string]any{"FOO": "1", "BAR": map[string]any{"X": "2"}}}}
	snap := data.ShowSnapshot{Schema: schema, Record: rec}
	names := func(rows []ShowPropRow) []string {
		var out []string
		for _, r := range rows {
			out = append(out, r.Name)
		}
		return out
	}

	full := names(ShowPropRows(snap, ShowOptions{ShowEmptyFields: true, ShowMetadata: true}, nil))
	if full[0] != "id" || full[1] != "host" || full[2] != "title" {
		t.Fatalf("rows do not follow fieldOrder: %v", full)
	}
	for _, want := range append([]string{"notes", "env.BAR.X", "env.FOO"}, data.UniversalFieldNames()...) {
		if !slices.Contains(full, want) {
			t.Fatalf("show-empty rows miss %q: %v", want, full)
		}
	}
	compact := names(ShowPropRows(snap, ShowOptions{}, nil))
	if slices.Contains(compact, "notes") || slices.Contains(compact, data.ColSnoozedUntil) || !slices.Contains(compact, "id") || !slices.Contains(compact, "env.FOO") {
		t.Fatalf("compact rows = %v, want only the properties that hold a value", compact)
	}
}
