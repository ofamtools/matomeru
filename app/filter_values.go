package app

import (
	"maps"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/widgets/table"
)

// A record table's rows answer the "/" line with the whole field set of
// their noun (data.QueryFieldSet: declared fields, the record envelope with
// star, pin, mark and archive, the hierarchy parent and root, and one field
// per declared relation), the same values a Zero-Field query and a record
// tree read. The table draws its columns; the query reads Row.Values.

// withFilterValues returns copies of records whose Fields also hold their
// relation values, root and workspace statuses (pinStatus, markStatus):
// one relation read for the noun's relations and one for the statuses.
func (a *App) withFilterValues(schema data.Schema, records []data.Record) []data.Record {
	if a.Store == nil || len(records) == 0 {
		return records
	}
	records = data.WithQueryExtras(records, a.Store.QueryExtrasFor(schema, records))
	return a.withWorkspaceStatuses(records)
}

// withWorkspaceStatuses sets each record's pinStatus and markStatus (held
// as relations from the workspace) in a copy of its Fields.
func (a *App) withWorkspaceStatuses(records []data.Record) []data.Record {
	rels := make([]string, 0, len(data.WorkspaceStatuses))
	byRel := map[string]data.WorkspaceStatus{}
	for _, st := range data.WorkspaceStatuses {
		rels = append(rels, st.Rel)
		byRel[st.Rel] = st
	}
	found, err := a.Store.RelationsOfKinds(rels...)
	if err != nil {
		a.fail("read pins and marks", err)
		return records
	}
	on := map[string]map[string]bool{} // "kind:id" -> field -> on
	for _, r := range found {
		st, ok := byRel[r.Kind]
		if !ok || r.From != data.WorkspaceRef {
			continue
		}
		key := data.RefText(r.To)
		if on[key] == nil {
			on[key] = map[string]bool{}
		}
		on[key][st.Field] = true
	}
	out := make([]data.Record, len(records))
	for i, rec := range records {
		fields := maps.Clone(rec.Fields)
		if fields == nil {
			fields = map[string]any{}
		}
		for _, st := range data.WorkspaceStatuses {
			if _, own := fields[st.Field]; own {
				continue
			}
			fields[st.Field] = st.Off
			if on[data.RefText(rec.Ref())][st.Field] {
				fields[st.Field] = st.On
			}
		}
		rec.Fields = fields
		out[i] = rec
	}
	return out
}

// applyFilterValues gives tbl (whose rows are records, in order) the field
// set of schema as QueryFields and each row the record's values.
func (a *App) applyFilterValues(tbl *table.Model, schema data.Schema, records []data.Record) {
	if len(records) != len(tbl.Rows) {
		return
	}
	records = a.withFilterValues(schema, records)
	defs := data.QueryFieldSet(schema)
	for i, rec := range records {
		tbl.Rows[i].Values = data.QueryFieldValues(rec, defs)
	}
	tbl.QueryFields = data.LibraryFieldDefs(defs, records, func(_, v string) string { return v })
}
