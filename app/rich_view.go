package app

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/query"
	"ofam.dev/ochazuke/ui"
)

// Bound trees over a query, such as the Rich view (defaults/pages/
// rich_view.json): a data page's tree whose props name a query (the text
// form of global search) and, optionally, a noun. Its rows are
// Store.Search's matches, through the same parser and pushdown as global
// search, the CLI and MCP; the query's @group: levels become the tree's
// group rows. The tree is a Zero-Field query target, so g z and the page's
// b regroup it; the query a Zero-Field edit applies is written back to the
// page (saveQuery), so a regroup survives a restart. Nothing here names a
// page, a noun or a route.

// treeSource is a query tree's memoized matches: the records Store.Search
// returned for key (the query and the noun) at store revision rev, and
// each record's values of the query's group fields. searches counts the
// searches run, so a redraw that searched again shows.
type treeSource struct {
	key      string
	rev      int64
	recs     []data.Record
	values   []map[string]any
	searches int
}

// sourcedTreeRecords is a query tree's rows and their group values: the
// memoized matches while the query and the records it reads have not
// changed, else a new search, registering the tree as a query target over
// them.
func (a *App) sourcedTreeRecords(treeID string, pt *pageTree, props mtmconfig.PageTreeProps) ([]data.Record, []map[string]any) {
	a.seedBoundTreeQuery(treeID, pt, props.Query)
	if a.Store == nil {
		return nil, nil
	}
	spec := a.boundTreeSpec(treeID, pt.query)
	raw, _ := json.Marshal(spec)
	key := props.Noun + "\x00" + string(raw)
	rev := a.storeRev()
	if pt.source.key == key && (pt.source.rev == rev || a.treeSourceKeeps(pt.source.rev, props.Noun)) {
		pt.source.rev = rev
		return pt.source.recs, pt.source.values
	}
	opt := data.SearchOptions{Limit: -1}
	if props.Noun != "" {
		opt.Kinds = []string{props.Noun}
	}
	search := spec.Clone()
	search.Group = nil
	res, err := a.Store.Search(search, opt)
	if err != nil {
		a.fail("search "+pt.query, err)
	}
	recs := make([]data.Record, 0, len(res.Hits))
	for _, hit := range res.Hits {
		recs = append(recs, hit.Record)
	}
	var fields []string
	for _, g := range spec.Group {
		if !slices.Contains(fields, g.Field) {
			fields = append(fields, g.Field)
		}
	}
	pt.source = treeSource{key: key, rev: rev, recs: recs, values: a.Store.QueryValues(recs, fields), searches: pt.source.searches + 1}
	a.setQueryTree(treeID, a.sourcedQueryTarget(props.Noun, recs, props.GroupPlacement))
	return pt.source.recs, pt.source.values
}

// treeSourceKeeps reports whether the matches read at rev still hold: no
// relation, undo or full rebuild since, and no write to the tree's noun (to
// any noun for a tree of every noun). It is pageCatalogKeeps' rule.
func (a *App) treeSourceKeeps(rev int64, noun string) bool {
	delta, err := a.Store.ChangedKindsSince(rev)
	if err != nil || delta.FullRebuild || delta.HasRelation {
		return false
	}
	if noun == "" {
		return len(delta.Kinds) == 0
	}
	return !delta.Kinds[noun]
}

// sourcedQueryTarget is a query tree as a Zero-Field target: every match
// (with its relations, root, pins and marks), the fields of every noun among
// them, and its group placement.
func (a *App) sourcedQueryTarget(noun string, recs []data.Record, placement string) queryTreeTarget {
	t := queryTreeTarget{kind: noun, sourced: true, placement: placement}
	var kinds []string
	byKind := map[string][]data.Record{}
	for _, rec := range recs {
		if byKind[rec.Kind] == nil {
			kinds = append(kinds, rec.Kind)
		}
		byKind[rec.Kind] = append(byKind[rec.Kind], rec)
	}
	if noun != "" && len(kinds) == 0 {
		kinds = []string{noun}
	}
	seen := map[string]bool{}
	for _, kind := range kinds {
		schema := a.schema(kind)
		t.records = append(t.records, a.withFilterValues(schema, byKind[kind])...)
		for _, fd := range data.QueryFieldSet(schema) {
			if !seen[fd.Name] {
				seen[fd.Name] = true
				t.defs = append(t.defs, fd)
			}
		}
	}
	return t
}

// seedBoundTreeQuery makes the page's query the tree's applied Zero-Field
// query when the page's query text changed (first draw, an agent's edit, a
// saved regroup), so Zero-Field starts from what the page shows.
func (a *App) seedBoundTreeQuery(treeID string, pt *pageTree, text string) {
	if pt.seeded && pt.query == text {
		return
	}
	pt.query, pt.seeded = text, true
	if a.zeroFieldSpecs == nil {
		a.zeroFieldSpecs = map[string]data.QuerySpec{}
	}
	if a.Store != nil {
		a.zeroFieldSpecs[treeID] = data.QuerySpecFromLibrary(a.Store.ParseSearch(text))
	}
}

// boundTreeSpec is what a query tree shows: the page query's text clause
// with its applied Zero-Field query (clauses, group levels, sort), which
// starts as the page query's own.
func (a *App) boundTreeSpec(treeID, text string) query.Spec {
	if a.Store == nil {
		return query.Spec{}
	}
	page := a.Store.ParseSearch(text)
	q, applied := a.zeroFieldSpecs[treeID]
	if !applied {
		return page
	}
	out := q.Library()
	out.Text = page.Text
	return out
}

// sourcedTreeSpec is boundTreeSpec of the query tree drawn as treeID.
func (a *App) sourcedTreeSpec(treeID string) query.Spec {
	pt, ok := a.pageTreeFor(treeID)
	if !ok {
		return query.Spec{}
	}
	return a.boundTreeSpec(treeID, pt.query)
}

// persistBoundTreeQuery writes the query a Zero-Field edit applied to a
// query tree back to its page when the tree's saveQuery says so: a stored
// page's root gets the new query (one change set, so u undoes it); a
// template page instance (rich:lane) is first recorded as a page of its
// own (slug = its route), which from then on overrides the template.
func (a *App) persistBoundTreeQuery(treeID string) {
	pt, page, props, ok := a.savedQueryTree(treeID)
	if !ok {
		return
	}
	text := strings.TrimSpace(query.FormatText(a.boundTreeSpec(treeID, pt.query)))
	if text == strings.TrimSpace(props.Query) {
		return
	}
	root := page.Root
	if target := root.Find(treeID); target != nil {
		target.Props = cloneProps(target.Props)
		target.Props["query"] = text
	}
	pt.query = text
	if err := a.savePageRoot(page, root, "save "+page.Slug+" query: "+text); err != nil {
		a.fail("save the page's query", err)
	}
}

// savedQueryTree is the query tree drawn as treeID, the page it is on and
// its props, when the tree saves its query (saveQuery).
func (a *App) savedQueryTree(treeID string) (*pageTree, mtmconfig.PageDefinition, mtmconfig.PageTreeProps, bool) {
	pt, ok := a.pageTreeFor(treeID)
	if !ok || a.Store == nil || pt.page == "" {
		return nil, mtmconfig.PageDefinition{}, mtmconfig.PageTreeProps{}, false
	}
	page, ok := a.pageData.pages[pt.page]
	node := page.Root.Find(treeID)
	if !ok || node == nil {
		return nil, mtmconfig.PageDefinition{}, mtmconfig.PageTreeProps{}, false
	}
	props, bound, _ := mtmconfig.BoundPageTree(*node)
	if !bound || !props.QuerySourced() || !a.boundTreeSaves(*node, props) {
		return nil, mtmconfig.PageDefinition{}, mtmconfig.PageTreeProps{}, false
	}
	return pt, page, props, true
}

// savePageRoot writes root as page's root: a patch of a stored page (one
// change set), else a new ui.page record with the page's slug, which from
// then on overrides the template instance it was drawn from.
func (a *App) savePageRoot(page mtmconfig.PageDefinition, root ui.ViewNode, summary string) error {
	value, err := pageRootValue(root)
	if err != nil {
		return err
	}
	if a.pageData.storedPages[page.ID] {
		_, _, err = a.Store.Patch(data.PatchInput{Ref: core.Ref{Kind: data.KindPage, ID: page.ID}, Fields: map[string]any{"root": value}, Summary: summary}, User)
		return err
	}
	_, _, err = a.Store.Create(data.CreateInput{Kind: data.KindPage, Fields: map[string]any{
		"title": page.Title, "slug": page.Slug, "pageKind": mtmconfig.AppPageKind, "root": value}}, User)
	return err
}

// boundTreeSaves is a bound tree's saveQuery as drawn: its saveQuery prop,
// or the setting its saveQuerySetting names.
func (a *App) boundTreeSaves(node ui.ViewNode, props mtmconfig.PageTreeProps) bool {
	if name, _ := node.Props["saveQuery"+mtmconfig.SettingPropSuffix].(string); name != "" {
		return a.settingBoolOr(name, props.SaveQuery)
	}
	return props.SaveQuery
}

func cloneProps(props map[string]any) map[string]any {
	out := make(map[string]any, len(props)+1)
	for k, v := range props {
		out[k] = v
	}
	return out
}

// pageRootValue is a page root as a ui.page record's root property.
func pageRootValue(root ui.ViewNode) (any, error) {
	raw, err := json.Marshal(root)
	if err != nil {
		return nil, err
	}
	var value map[string]any
	return value, json.Unmarshal(raw, &value)
}

// pageTreeMarkdown is a bound tree drawn as one Markdown document: its rows
// exported with branch rows as headings by depth (exportBranches, default
// headings) and the document's sections on rails (headingLayout outline).
func pageTreeMarkdown(node ui.ViewNode, props mtmconfig.PageTreeProps) ui.ViewNode {
	tm := ui.ViewNode{Kind: ui.KindTree, Props: cloneProps(node.Props)}
	tm.Props["exportBranches"] = cmp.Or(props.ExportBranches, ui.ExportBranchHeadings)
	return ui.ViewNode{
		ID: node.ID, Kind: ui.KindMarkdown, Scope: node.Scope, Focusable: node.Focusable, Facts: node.Facts,
		Traits: []string{"nav", "scroll"},
		Props:  map[string]any{"markdown": ui.ExportMarkdown(tm), "headingLayout": ui.HeadingOutline, "wrap": true},
	}
}

// addPageFacts gives a data page's root the generic page facts: pageRef
// (ui.page:<id>, when the page is a stored record) and pageTask (task:<id>,
// when the page has a task), so a key row can act on the page itself
// (task.note.reply {ref: $facts.pageRef}).
func (a *App) addPageFacts(root *ui.ViewNode, page mtmconfig.PageDefinition) {
	facts := map[string]any{}
	if a.pageData != nil && a.pageData.storedPages[page.ID] {
		facts["pageRef"] = data.RefText(core.Ref{Kind: data.KindPage, ID: page.ID})
	}
	if page.Task != "" {
		facts["pageTask"] = data.RefText(core.Ref{Kind: data.KindTask, ID: page.Task})
	}
	if len(facts) == 0 {
		return
	}
	root.Facts = mergePageValues(root.Facts, facts)
}

// richTreeSearches is how many searches the query tree drawn as treeID has
// run (tests read it).
func (a *App) richTreeSearches(treeID string) int {
	if pt, ok := a.pageTreeFor(treeID); ok {
		return pt.source.searches
	}
	return 0
}
