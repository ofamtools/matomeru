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

// With FieldGroups the Props rows (and the edit form's fields) go title,
// toggle, choice, value, text, long, ref; the noun's fieldOrder orders a group; nil
// FieldGroups keeps the noun's field order alone.
func TestFieldGroupsOrderRowsAndEditForm(t *testing.T) {
	schema := data.Schema{Kind: "mixed", SummaryField: "title", FieldOrder: []string{"done", "size"},
		Fields: []data.FieldSpec{
			{Name: "title", Type: core.ParamString},
			{Name: "owner", Type: core.ParamRef},
			{Name: "body", Type: core.ParamString, Role: data.FieldRoleBody},
			{Name: "count", Type: core.ParamInt},
			{Name: "status", Type: core.ParamString, Enum: []string{"todo", "done"}},
			{Name: "size", Type: core.ParamString, Enum: []string{"s", "l"}},
			{Name: "urgent", Type: core.ParamBool},
			{Name: "done", Type: core.ParamBool},
		}}
	snap := data.ShowSnapshot{Schema: schema, Record: data.Record{Kind: "mixed", ID: "m1", Fields: map[string]any{"title": "x"}}}
	declaredNames := map[string]bool{}
	for _, f := range schema.Fields {
		declaredNames[f.Name] = true
	}
	rowNames := func(groups []string) []string {
		var out []string
		for _, r := range ShowPropRows(snap, ShowOptions{ShowEmptyFields: true, ShowMetadata: true, FieldGroups: groups}, nil) {
			if _, declared := declaredNames[r.Name]; declared || r.Name == data.ColPinStatus || r.Name == data.ColCreatedAt {
				out = append(out, r.Name)
			}
		}
		return out
	}
	want := []string{"title", "done", "urgent", data.ColPinStatus, "size", "status", "count", data.ColCreatedAt, "body", "owner"}
	if got := rowNames(data.DefaultFieldGroups); !slices.Equal(got, want) {
		t.Fatalf("grouped rows = %v, want %v", got, want)
	}
	if got := rowNames(nil); !slices.Equal(got[:4], []string{"done", "size", "title", "owner"}) { // fieldOrder, then schema order
		t.Fatalf("schema order rows = %v", got)
	}
	var form []string
	for _, p := range EditFields(schema, nil, EditOptions{FieldGroups: data.DefaultFieldGroups}) {
		form = append(form, p.Name)
	}
	if wantForm := []string{"title", "done", "urgent", "size", "status", "count", "body", "owner"}; !slices.Equal(form, wantForm) {
		t.Fatalf("edit form = %v, want %v", form, wantForm)
	}
}
