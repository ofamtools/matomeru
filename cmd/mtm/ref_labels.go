package main

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// labelRefProperties rewrites, in the text rows of recs (rows[i] is
// recordProperties of recs[i]), every value that names records
// (data.ValueRefs) as each record's chip label with its kind:id beside it,
// "Ship the labels (task:86218e2dfd81)", all read in one batch. A dangling
// ref reads "missing task 86218e2dfd81 (task:86218e2dfd81)". JSON output
// never passes through here: it keeps the stored values.
func labelRefProperties(store *data.Store, recs []data.Record, rows []oden.Object) {
	var refs []core.Ref
	for _, rec := range recs {
		refs = append(refs, data.RecordRefs(schemaOf(store, rec.Kind), rec)...)
	}
	if len(refs) == 0 {
		return
	}
	resolved := store.ResolveRefsFor(refs)
	label := func(r core.Ref) string {
		return resolved.Presentation(r, data.FormChip).Label + " (" + data.RefText(r) + ")"
	}
	for i, rec := range recs {
		schema := schemaOf(store, rec.Kind)
		for j, f := range rows[i] {
			spec, _ := schema.Field(f.Key)
			if named := data.ValueRefs(spec, f.Value); len(named) > 0 {
				rows[i][j].Value = data.JoinLabels(named, label)
			}
		}
	}
}
