package app

import (
	"fmt"
	"maps"
	"slices"

	"ofam.dev/matomeru/data"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

// spaceDef is one space: its table and noun (layout hierarchy: a noun index,
// tree or table), and the columns the table shows (nil = the schema's
// default columns). A space with a detail panel shows fewer columns.
type spaceDef struct {
	id, title, table, kind, layout string
	focus                          string
	columns                        []table.Column
	legacy                         bool
	tabSetting                     string // off: left out of the top tab strip
}

type pageData struct {
	files      mtmconfig.PageFiles
	extensions map[string][]mtmconfig.PageDefinition
	spaces     []spaceDef
	pages      map[string]mtmconfig.PageDefinition
	templates  []mtmconfig.PageDefinition
	instances  map[string]bool // template routes opened so far, re-expanded on refresh
	tables     map[string]mtmconfig.PageTableProps
	trees      map[string]*pageTree
	// storedPages are the IDs of the pages that are ui.page records.
	storedPages map[string]bool
	warnings    map[string]bool
	revision    int64
	valid       bool
	generation  uint64
	drawing     bool // a page that composes pages is being drawn to find the index the focus is in
}

func (a *App) initPageData() {
	files, err := mtmconfig.LoadPages(a.opts.ConfigDir)
	if err != nil {
		a.warn("pages: %v", err)
	}
	a.pageData = &pageData{files: files, warnings: map[string]bool{}}
}

func (a *App) refreshPageData() {
	catalog := a.pageData
	if catalog == nil {
		return
	}
	rev := a.storeRev()
	if catalog.valid && catalog.revision == rev {
		return
	}
	if a.pageCatalogKeeps(catalog, rev) {
		catalog.revision = rev
		return
	}
	var extensions []mtmconfig.PageDefinition
	for _, binary := range slices.Sorted(maps.Keys(catalog.extensions)) {
		extensions = append(extensions, catalog.extensions[binary]...)
	}
	stored := a.storedAppPages()
	catalog.storedPages = map[string]bool{}
	for _, page := range stored {
		catalog.storedPages[page.ID] = true
	}
	definitions, err := catalog.files.Resolve(extensions, stored)
	if err != nil {
		a.pageWarning(err.Error())
	}
	catalog.spaces = spaceDefs(definitions)
	catalog.pages = map[string]mtmconfig.PageDefinition{}
	catalog.tables = map[string]mtmconfig.PageTableProps{}
	catalog.templates = nil
	for _, page := range definitions {
		if page.PageKind == mtmconfig.TemplatePageKind {
			catalog.templates = append(catalog.templates, page)
			continue
		}
		if page.PageKind == mtmconfig.AppPageKind {
			a.addCatalogPage(page)
		}
	}
	for _, route := range slices.Sorted(maps.Keys(catalog.instances)) {
		delete(catalog.instances, route)
		a.templatePage(route)
	}
	catalog.revision, catalog.valid = rev, true
	catalog.generation++
}

// pageCatalogKeeps reports whether the catalog read at an earlier revision
// still holds at rev: only page records feed it, so writes to other nouns
// leave it (and every table keyed on its generation) as it is.
func (a *App) pageCatalogKeeps(catalog *pageData, rev int64) bool {
	if !catalog.valid || rev < catalog.revision || a.Store == nil {
		return false
	}
	delta, err := a.Store.ChangedKindsSince(catalog.revision)
	return err == nil && !delta.FullRebuild && !delta.Kinds[data.KindPage]
}

// addCatalogPage registers an app page (authored, or a template instance)
// and its bound tables.
func (a *App) addCatalogPage(page mtmconfig.PageDefinition) {
	for _, warning := range page.PropWarnings() {
		a.pageWarning(page.Slug + ": " + warning)
	}
	a.pageData.pages[page.Slug] = page
	walkPageNodes(page.Root, func(n ui.ViewNode) {
		if props, bound, _ := mtmconfig.BoundPageTable(n); bound {
			a.pageData.tables[n.ID] = props
		}
	})
}

func (a *App) pageWarning(message string) {
	if !a.pageData.warnings[message] {
		a.pageData.warnings[message] = true
		a.warn("pages: %s", message)
	}
}

func (a *App) storedAppPages() []mtmconfig.PageDefinition {
	if a.Store == nil {
		return nil
	}
	res, err := a.Store.Query(data.Query{Kind: data.KindPage, FilterField: "pageKind", Query: mtmconfig.AppPageKind})
	if err != nil {
		a.pageWarning(err.Error())
		return nil
	}
	var pages []mtmconfig.PageDefinition
	for _, record := range res.Items {
		if record.Text("pageKind") != mtmconfig.AppPageKind {
			continue
		}
		page, err := mtmconfig.PageFromRecord(record)
		if err != nil {
			a.pageWarning(record.ID + ": " + err.Error())
			continue
		}
		pages = append(pages, page)
	}
	return pages
}

func walkPageNodes(root ui.ViewNode, visit func(ui.ViewNode)) {
	visit(root)
	for _, child := range root.Children {
		walkPageNodes(child, visit)
	}
}

func configuredSpace(page mtmconfig.PageDefinition) spaceDef {
	sp := spaceDef{id: page.Slug, title: page.Title, tabSetting: page.TabSetting}
	walkPageNodes(page.Root, func(n ui.ViewNode) {
		if sp.focus == "" && n.Focusable {
			sp.focus = n.ID
		}
		if sp.table == "" {
			if props, bound, _ := mtmconfig.BoundPageTable(n); bound {
				sp.table, sp.kind, sp.layout = n.ID, props.Noun, props.Layout
			}
		}
	})
	return sp
}

// spaceDefs keeps the authored tab group between the legacy tabs and the
// remaining standard tabs while those tabs are still being migrated.
func spaceDefs(pages []mtmconfig.PageDefinition) []spaceDef {
	var out []spaceDef
	for _, sp := range legacySpaces {
		if sp.legacy {
			out = append(out, sp)
		}
	}
	for _, page := range pages {
		if page.PageKind == mtmconfig.AppPageKind {
			out = append(out, configuredSpace(page))
		}
	}
	for _, sp := range legacySpaces {
		if !sp.legacy {
			out = append(out, sp)
		}
	}
	return out
}

func bundledSpaces() []spaceDef {
	pages, _ := (mtmconfig.PageFiles{}).Resolve(nil, nil)
	return spaceDefs(pages)
}

func (a *App) spaceDefs() []spaceDef {
	if a.pageData == nil {
		return spaces
	}
	a.refreshPageData()
	return a.pageData.spaces
}

func (a *App) configuredTable(id string) (mtmconfig.PageTableProps, bool) {
	if a.pageData == nil {
		return mtmconfig.PageTableProps{}, false
	}
	a.refreshPageData()
	props, ok := a.pageData.tables[id]
	return props, ok
}

func (a *App) pageColumnsCacheKey(id string) string {
	if _, ok := a.configuredTable(id); ok {
		return fmt.Sprintf("|columns=%d", a.pageData.generation)
	}
	return ""
}

func (a *App) pageColumns(id string, fallback []table.Column) []table.Column {
	props, ok := a.configuredTable(id)
	if !ok || props.Columns == nil {
		return fallback
	}
	columns := make([]table.Column, len(props.Columns))
	for i, col := range props.Columns {
		columns[i] = table.Column(col)
	}
	return columns
}

func (a *App) mountPageDefinitions(binary string, definitions []mtmconfig.PageDefinition) {
	if a.pageData == nil {
		return
	}
	if len(definitions) == 0 && a.pageData.extensions[binary] == nil {
		return
	}
	if a.pageData.extensions == nil {
		a.pageData.extensions = map[string][]mtmconfig.PageDefinition{}
	}
	a.pageData.extensions[binary] = definitions
	a.pageData.valid = false
	a.projectCtrl().topTabsCache = nil
}

// renderDataPage draws the data page route for s: its focus, and the inner
// size each panel was drawn at last frame.
func (a *App) renderDataPage(route string, s core.State) (ui.ViewNode, bool) {
	if a.pageData == nil {
		return ui.ViewNode{}, false
	}
	a.refreshPageData()
	page, ok := a.pageData.pages[route]
	if !ok {
		if page, ok = a.templatePage(route); !ok {
			return ui.ViewNode{}, false
		}
	}
	root := a.bindDataPage(page, pageBinding{focus: s.Pages[route].FocusID, inner: s.Layout.InnerRects})
	a.bindPageTrees(&root, route)
	a.addPageFacts(&root, page)
	a.hydratePageRefCards(&root)
	return root, true
}

// bindDataPage binds page's tree with b's focus, inner rects and depth (the
// number of pages it is composed inside), and the page's own bound tables,
// trees and the tables whose cursor a route panel follows.
func (a *App) bindDataPage(page mtmconfig.PageDefinition, b pageBinding) ui.ViewNode {
	b.tables, b.trees, b.drives = map[string]*table.Model{}, map[string]ui.ViewNode{}, map[string]bool{}
	walkPageNodes(page.Root, func(n ui.ViewNode) {
		if props, bound, _ := mtmconfig.BoundPageTable(n); bound {
			b.tables[n.ID] = a.records(n.ID, props.Noun)
			if kind := a.kindOfTable(n.ID); props.Layout == mtmconfig.TableLayoutHierarchy && a.tableShowsTree(n.ID, kind) {
				b.trees[n.ID] = a.indexTreeView(n.ID, kind, n.ID+".tree")
			}
		}
		if n.Props["selectionView"] == mtmconfig.SelectionViewRoute {
			if of, _ := n.Props["selectionOf"].(string); of != "" {
				b.drives[of] = true
			}
		}
	})
	return a.bindPageNode(page.Root, b)
}

// pageBinding is what a data page's bound widgets draw: each bound table's
// records, the tree of each noun index that shows as one, and the page's
// focus (what a selection panel's Show page says "enter" opens), and each
// node's inner rect last frame (the width a selection panel's Show page fits).
// drives holds the tables whose cursor a route panel follows; depth counts
// the pages this one is composed inside.
type pageBinding struct {
	tables map[string]*table.Model
	trees  map[string]ui.ViewNode
	drives map[string]bool
	focus  string
	inner  map[string]layout.Rect
	depth  int
}

func (a *App) bindPageNode(node ui.ViewNode, b pageBinding) ui.ViewNode {
	a.applyPageSettingProps(&node, b.inner)
	if panel, ok := b.trees[node.ID]; ok {
		return withDrivesFact(indexTreeSlot(node, panel), b.drives[node.ID])
	}
	tables := b.tables
	if tbl := tables[node.ID]; tbl != nil {
		return withDrivesFact(projectPageTable(node, tbl, a.kindOfTable(node.ID)), b.drives[node.ID])
	}
	node.Children = slices.Clone(node.Children)
	for i, child := range node.Children {
		node.Children[i] = a.bindPageNode(child, b)
	}
	props, _ := mtmconfig.BoundPagePanel(node)
	if panel, ok := b.trees[props.SummaryOf]; ok {
		node.Badges = append(slices.Clone(node.Badges), panel.Badges...)
		node.Facts = mergePageValues(node.Facts, panel.Facts)
	} else if tbl := tables[props.SummaryOf]; tbl != nil {
		index := a.indexView(a.schema(a.kindOfTable(props.SummaryOf)), tbl, node.ID, props.SummaryOf)
		node.Badges = append(slices.Clone(node.Badges), index.Badges...)
		node.Facts = mergePageValues(node.Facts, index.Facts)
		node.Actions = append(slices.Clone(node.Actions), index.Actions...)
	}
	node = withDrivesFact(node, b.drives[props.SummaryOf]) // the summary panel's keys read its list's facts
	if tbl := tables[props.SelectionOf]; tbl != nil && a.Store != nil {
		a.bindSelectionOf(&node, props, tbl, b)
	}
	return node
}

// indexTreeSlot is what a noun index table's slot draws while it shows as a
// tree: the tree (its ID is the table's) from the tree panel, with the
// panel's facts (isTree, hoisted, ...) for the keys of the slot's scope.
func indexTreeSlot(authored, panel ui.ViewNode) ui.ViewNode {
	if len(panel.Children) == 0 {
		return authored
	}
	slot := panel.Children[0]
	slot.Facts = mergePageValues(panel.Facts, slot.Facts)
	return slot
}

func projectPageTable(node ui.ViewNode, tbl *table.Model, kind string) ui.ViewNode {
	view := tbl.View(node.ID)
	if node.Scope == "" {
		node.Scope = view.Scope
	}
	node.Ref = view.Ref
	if node.Ref == nil {
		node.Ref = &core.Ref{Kind: kind}
		if node.Scope == "" {
			node.Scope = kind
		}
	}
	node.Props = mergePageValues(node.Props, view.Props)
	node.Facts = mergePageValues(node.Facts, view.Facts)
	if node.Facts == nil {
		node.Facts = map[string]any{}
	}
	node.Facts["hasFilter"] = tbl.Query != ""
	node.Badges = append(slices.Clone(node.Badges), view.Badges...)
	node.Unread = view.Unread
	return node
}

func mergePageValues(authored, runtime map[string]any) map[string]any {
	if len(authored) == 0 && len(runtime) == 0 {
		return nil
	}
	merged := make(map[string]any, len(authored)+len(runtime))
	maps.Copy(merged, authored)
	maps.Copy(merged, runtime)
	return merged
}
