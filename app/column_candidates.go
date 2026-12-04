package app

import (
	"slices"
	"strings"
	"sync"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/table"
)

// Every property of a noun can be a column of its tables, and the list of
// them is known without reading the noun's records:
//
//   - the noun's field set (data.QueryFieldSet): id, kind, the declared
//     fields, every property every record has (star, pin, mark, archive,
//     snooze, the timestamps, the revision), the hierarchy parent and root,
//     and one field per declared relation;
//   - the universal properties (data/universal_fields.json), the tags and
//     the flags;
//   - the properties records hold that no schema declares: for a stored
//     noun the store's prop tallies (data/prop_tallies.go, kept by triggers
//     as records are written); for a served noun the props its source's
//     records held when they arrived (data.Snapshot.Props). Both are kept
//     when records are written or delivered, never computed by going
//     through the records when a picker opens or a page draws.

// knownPropsCache is the store's prop tallies by kind, read again when the
// store's revision moves (the tallies move with every write).
type knownPropsCache struct {
	mu     sync.Mutex
	rev    int64
	read   bool
	byKind map[string][]string
}

// storedProps are the props stored records of kind hold a value in, from
// the tallies, sorted. One lookup of the tally table per store revision.
func (a *App) storedProps(kind string) []string {
	if a.Store == nil || kind == "" {
		return nil
	}
	c := &a.nav.knownProps
	rev := a.storeRev()
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.read || c.rev != rev {
		usage, err := a.Store.FieldUsage(nil)
		if err != nil {
			return c.byKind[kind] // a failed read keeps what there was
		}
		c.byKind = map[string][]string{}
		for k, props := range usage {
			names := make([]string, 0, len(props))
			for name := range props {
				names = append(names, name)
			}
			slices.Sort(names)
			c.byKind[k] = names
		}
		c.rev, c.read = rev, true
	}
	return slices.Clone(c.byKind[kind])
}

// servedProps are the props a served noun's records held when its source
// last delivered them; nil for a stored noun.
func (a *App) servedProps(kind string) []string {
	if !a.isExternalKind(kind) || a.ext.readCache == nil {
		return nil
	}
	return a.ext.readCache.Props(kind)
}

// nounPropertyKeys are every property of kind as column keys, each once:
// the field set in its order, the universal properties, tags and flags,
// then the props records hold that the schema does not declare, sorted.
func (a *App) nounPropertyKeys(kind string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(k string) {
		if k != "" && k != views.AnyField && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, fd := range data.QueryFieldSet(a.schema(kind)) {
		add(fd.Name)
	}
	for _, k := range append([]string{tagsCell, views.FlagsField}, data.UniversalFieldNames()...) {
		add(k)
	}
	extra := append(a.storedProps(kind), a.servedProps(kind)...)
	slices.Sort(extra)
	for _, k := range extra {
		add(k)
	}
	return out
}

// fillPropertyCells gives each row a cell for every key in keys it has none
// for, from the row's property values (Row.Values: relations, root, pin and
// mark, the parent): references show the records' labels, one value shows
// as every row shows it (a two-state one as its toggle badge), lists are
// joined.
func (a *App) fillPropertyCells(tbl *table.Model, schema data.Schema, keys []string) {
	type pending struct {
		row  int
		key  string
		refs []core.Ref
	}
	var todo []pending
	var all []core.Ref
	for i := range tbl.Rows {
		row := &tbl.Rows[i]
		for _, key := range keys {
			v, ok := row.Values[key]
			if _, has := row.Cells[key]; has || !ok {
				continue
			}
			if row.Cells == nil {
				row.Cells = map[string]any{}
			}
			cell, refs := a.propertyValueCell(schema, key, v)
			if refs != nil {
				todo = append(todo, pending{row: i, key: key, refs: refs})
				all = append(all, refs...)
				continue
			}
			row.Cells[key] = cell
		}
	}
	if len(todo) == 0 {
		return
	}
	names := a.refLabels(all)
	for _, p := range todo {
		tbl.Rows[p.row].Cells[p.key] = data.JoinLabels(p.refs, func(r core.Ref) string { return names[r] })
	}
}

// propertyValueCell is the cell of one property value as Row.Values holds
// it, or, when every value names a record, those references (labelled by
// the caller in one batch).
func (a *App) propertyValueCell(schema data.Schema, key string, v any) (any, []core.Ref) {
	texts := valueTexts(v)
	refs := make([]core.Ref, 0, len(texts))
	for _, t := range texts {
		if r, ok := a.refOfText(t); ok {
			refs = append(refs, r)
		}
	}
	if len(texts) > 0 && len(refs) == len(texts) {
		return nil, refs
	}
	if len(texts) == 1 {
		return views.PropertyCell(schema, key, texts[0]), nil
	}
	return strings.Join(texts, ", "), nil
}

// valueTexts are the texts of a property value as Row.Values holds it.
func valueTexts(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			out = append(out, data.Text(e))
		}
		return out
	case nil:
		return nil
	}
	return []string{data.Text(v)}
}

// refOfText reads "kind:id" text as a reference to a record of a registered
// noun.
func (a *App) refOfText(text string) (core.Ref, bool) {
	kind, id, ok := strings.Cut(strings.TrimSpace(text), ":")
	if !ok || kind == "" || id == "" || a.Store == nil {
		return core.Ref{}, false
	}
	if _, known := a.Store.Registry().Get(kind); !known {
		return core.Ref{}, false
	}
	return core.Ref{Kind: kind, ID: id}, true
}
