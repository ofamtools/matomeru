package app

import (
	"reflect"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/query"
	"ofam.dev/ochazuke/widgets/tree"
)

// Record trees answer Zero-Field queries through ochazuke's tree query
// (filter keeping ancestors, sibling sort, group nodes): the app fills each
// record node's Fields from its noun's field set (data.QueryFieldSet:
// schema fields, the envelope, relations, the parent field and root) and
// hands the tree the applied spec. The tree draws it; nothing here filters,
// sorts or groups.

// SetQueryTreeGroupPlacement is where a tree's group nodes go: parent (each
// parent's children grouped under it) or root (groups at the top). A tree
// overrides it with query.treeGroupPlacement.<tree id>.
const (
	SetQueryTreeGroupPlacement     = "query.treeGroupPlacement"
	setQueryTreeGroupPlacementPage = SetQueryTreeGroupPlacement + "."
)

// queryTreeFields builds a query tree's field set and every record's
// values: the records with their relations and root (one relation read),
// the field definitions with reference options labelled by their targets.
func (a *App) queryTreeFields(kind string, records []data.Record) queryTreeTarget {
	schema := a.schema(kind)
	records = a.withFilterValues(schema, records)
	defs := data.QueryFieldSet(schema)
	var refs data.ResolvedRefs
	if a.Store != nil {
		refs = a.Store.ResolveRefsFor(data.QueryRefs(schema, records))
		refs.Presentations = a.presentations()
	}
	labels := data.NewClauseLabels(schema, records, refs)
	values := make(map[string]map[string]any, len(records))
	for _, rec := range records {
		values[rec.ID] = data.QueryFieldValues(rec, defs)
	}
	return queryTreeTarget{
		kind:    kind,
		records: records,
		values:  values,
		defs:    defs,
		lib:     data.LibraryFieldDefs(defs, records, labels.Value),
	}
}

// fillTreeQueryFields sets the Fields of every record node of treeID (a node
// whose Ref is one of the tree's records) from the noted field values.
func (a *App) fillTreeQueryFields(treeID string, nodes []tree.Node) {
	t, ok := a.queryTree(treeID)
	if !ok {
		return
	}
	var walk func([]tree.Node)
	walk = func(ns []tree.Node) {
		for i := range ns {
			if ref := ns[i].Ref; ref != nil && ref.Kind == t.kind {
				if v, has := t.values[ref.ID]; has {
					ns[i].Fields = v
				}
			}
			walk(ns[i].Children)
		}
	}
	walk(nodes)
}

// treeGroupPlacement is treeID's group placement: its own
// query.treeGroupPlacement.<id> setting, else query.treeGroupPlacement.
func (a *App) treeGroupPlacement(treeID string) string {
	def := tree.GroupPlaceParent
	if t, ok := a.queryTree(treeID); ok && t.placement != "" {
		def = t.placement
	} else if a != nil && a.cfg != nil && a.cfg.Settings != nil {
		def = a.cfg.Settings.String(SetQueryTreeGroupPlacement, def)
	}
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return def
	}
	return a.cfg.Settings.String(setQueryTreeGroupPlacementPage+treeID, def)
}

// treeLibrarySpec is the spec treeID's tree draws: its applied Zero-Field
// query when trees honour queries (filter.inPlaceTree), else none. A
// sourced tree's rows already are the query's matches in order, so it
// draws only the query's group levels.
func (a *App) treeLibrarySpec(treeID string) query.Spec {
	if t, ok := a.queryTree(treeID); ok && t.sourced {
		return query.Spec{Group: a.sourcedTreeSpec(treeID).Group}
	}
	if !a.inPlaceTreeFilterEnabled() || a.zeroFieldSpecs == nil {
		return query.Spec{}
	}
	return a.zeroFieldSpecs[treeID].Library()
}

// applyTreeQuerySpec hands tm treeID's applied query, field set and group
// placement. It only writes when one changed, because a new spec resets the
// tree's scroll offset.
func (a *App) applyTreeQuerySpec(treeID string, tm *tree.Model) {
	if tm == nil {
		return
	}
	spec := a.treeLibrarySpec(treeID)
	var fields []query.FieldDef
	if t, ok := a.queryTree(treeID); ok {
		fields = t.lib
	}
	if !reflect.DeepEqual(tm.Spec, spec) || !reflect.DeepEqual(tm.QueryFields, fields) {
		tm.SetQuerySpec(spec, fields)
	}
	if p := a.treeGroupPlacement(treeID); tm.GroupPlacement != p {
		tm.SetGroupPlacement(p)
	}
}

// treeQueryContextIDs are the record nodes of nodes that treeID's query
// filter does not match: the tree keeps them only as ancestors of matches,
// so they are styled as context. Nil when the query does not filter.
func (a *App) treeQueryContextIDs(treeID string, nodes []tree.Node) map[string]bool {
	spec := a.treeLibrarySpec(treeID)
	if !spec.HasFilter() {
		return nil
	}
	var fields []query.FieldDef
	if t, ok := a.queryTree(treeID); ok {
		fields = t.lib
	}
	c := query.Compile(spec, fields)
	out := map[string]bool{}
	var walk func([]tree.Node)
	walk = func(ns []tree.Node) {
		for _, nd := range ns {
			if nd.Fields != nil && !c.Match(tree.NodeGetter(nd)) {
				out[nd.ID] = true
			}
			walk(nd.Children)
		}
	}
	walk(nodes)
	return out
}

// styleTreeQueryContext marks the nodes treeID's query keeps only for
// context, together with the outline view's own context nodes.
func (a *App) styleTreeQueryContext(treeID string, nodes []tree.Node, viewContext map[string]bool, style views.FilterViewStyleOptions) {
	ctx := a.treeQueryContextIDs(treeID, nodes)
	for id := range viewContext {
		if ctx == nil {
			ctx = map[string]bool{}
		}
		ctx[id] = true
	}
	views.ApplyFilterViewStyling(nodes, ctx, style)
}
