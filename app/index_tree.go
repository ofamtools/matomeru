package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
	"ofam.dev/ochazuke/widgets/tree"
)

// A noun index is a table whose page data says layout: hierarchy (2 Work's
// table, every index:<kind> page's): it shows its noun's hierarchy as a tree
// when the noun has one (work.hierarchyLayout, the schema's defaultView and
// g t choose), mirrored into the table so a switch keeps the focused record.
// Nothing here names a page, a table or a kind.

// pageIndexTable is a page's noun index table and its noun (a space's, an
// authored page's or a template instance's): false when the page has none.
func (a *App) pageIndexTable(pageID string) (id, kind string, ok bool) {
	sp, found := a.pageSpace(pageID)
	if !found || sp.table == "" || sp.layout != mtmconfig.TableLayoutHierarchy {
		return "", "", false
	}
	return sp.table, a.kindOfTable(sp.table), true
}

// activeIndexTable is the noun index of the active page the keys act on:
// on a page that composes other pages (a route panel), the index nearest
// the focus (the one the focused region belongs to); else the page's own.
// root is the drawn page when the caller has it (nil: drawn here; while the
// page is being drawn, the page's own index).
func (a *App) activeIndexTable(s core.State, root *ui.ViewNode) (id, kind string, ok bool) {
	var page mtmconfig.PageDefinition
	found := false
	if a.pageData != nil {
		page, found = a.pageData.pages[s.ActivePage] // an open template page is registered here
	}
	if found && composesPages(page.Root) && (root != nil || !a.pageData.drawing) {
		if root == nil {
			a.pageData.drawing = true
			view := a.View(s)
			a.pageData.drawing = false
			root = &view
		}
		for _, f := range ui.ContextChain(*root, s.ActiveFrame().FocusID, nil) {
			if id, ok := a.nearestIndexTable(root.ByID(f.NodeID)); ok {
				return id, a.kindOfTable(id), true
			}
		}
	}
	return a.pageIndexTable(s.ActivePage)
}

// nearestIndexTable is the first noun index table in n's subtree.
func (a *App) nearestIndexTable(n *ui.ViewNode) (string, bool) {
	if n == nil {
		return "", false
	}
	if props, bound := a.configuredTable(n.ID); bound && props.Layout == mtmconfig.TableLayoutHierarchy {
		return n.ID, true
	}
	for i := range n.Children {
		if id, ok := a.nearestIndexTable(&n.Children[i]); ok {
			return id, true
		}
	}
	return "", false
}

// composesPages reports whether a page tree holds a route panel.
func composesPages(root ui.ViewNode) bool {
	found := false
	walkPageNodes(root, func(n ui.ViewNode) {
		found = found || n.Props["selectionView"] == mtmconfig.SelectionViewRoute
	})
	return found
}

// pageSpace is a page's space definition: a space, an authored page or a
// template instance.
func (a *App) pageSpace(pageID string) (spaceDef, bool) {
	for _, sp := range a.spaceDefs() {
		if sp.id == pageID {
			return sp, true
		}
	}
	if page, found := a.templatePage(pageID); found {
		return configuredSpace(page), true
	}
	var none spaceDef
	return none, false
}

// isIndexTable reports whether a table is a noun index.
func (a *App) isIndexTable(id string) bool {
	if props, ok := a.configuredTable(id); ok {
		return props.Layout == mtmconfig.TableLayoutHierarchy
	}
	return slices.ContainsFunc(a.spaceDefs(), func(sp spaceDef) bool {
		return sp.table == id && sp.layout == mtmconfig.TableLayoutHierarchy
	})
}

// tableShowsTree reports whether an index table of kind shows as a tree: its
// noun resolves to tree layout and no table filter, sort or group the tree
// cannot draw is active. With filter.inPlaceTree (the default) the tree draws
// a `/` filter and a Zero-Field filter, sort and group itself (ochazuke's
// tree query: group nodes under each parent or at the root); a group or a
// sort set on the table alone (o, O, the classic pickers), still shows the
// table.
func (a *App) tableShowsTree(id, kind string) bool {
	if a.workLayoutFor(kind) != WorkTasksLayoutTree {
		return false
	}
	inPlace := a.inPlaceTreeFilterEnabled()
	if tbl := a.nav.tables[id]; tbl != nil && ((tbl.GroupField != "" && !(inPlace && a.queryOwnsGroup(id, tbl))) || (tbl.SortField != "" && !(inPlace && a.queryOwnsSort(id, tbl))) || (tbl.Query != "" && !inPlace)) {
		return false
	}
	return inPlace || !a.hasActiveZeroFieldFilter(id)
}

// queryOwnsGroup reports whether tbl's group is the one its Zero-Field
// query applied, which the tree draws as group nodes.
func (a *App) queryOwnsGroup(id string, tbl *table.Model) bool {
	return tbl.GroupField == a.zeroFieldSpecs[id].GroupField()
}

// queryOwnsSort reports whether tbl's sort is the one its Zero-Field query
// applied, which the tree draws as a sibling order.
func (a *App) queryOwnsSort(id string, tbl *table.Model) bool {
	keys := a.zeroFieldSpecs[id].SortKeys()
	return len(keys) > 0 && tbl.SortField == keys[0].Field
}

// syncIndexTreeToTable selects the tree's focused record in its index table
// (a tree that mirrors no table is left alone).
func (a *App) syncIndexTreeToTable(treeID, kind string, tm *tree.Model) {
	if tm == nil || tm.SelectedID == "" || !a.isIndexTable(treeID) {
		return
	}
	if tbl := a.nav.tables[treeID]; tbl != nil {
		refID := data.RefText(core.Ref{Kind: kind, ID: tm.SelectedID})
		if selectRow(tbl, refID) {
			a.trees.indexRowID[treeID] = refID
		}
	}
}

func (a *App) syncTableSelectionIntoIndexTree(id, kind string, tbl *table.Model, tm *tree.Model, csActive bool) {
	if csActive || tbl == nil {
		return
	}
	row, ok := tbl.FocusedRow()
	if !ok || row.ID == "" || row.Ref == nil || row.Ref.Kind != kind {
		return
	}
	prevSynced := a.trees.indexRowID[id]
	if (prevSynced != "" && row.ID != prevSynced) || tm.SelectedID == "" {
		tm.SelectedID = row.Ref.ID
		a.trees.indexRowID[id] = row.ID
	}
}

func (a *App) syncIndexTreeSelectionIntoTable(id, kind string, tbl *table.Model, tm *tree.Model) {
	if tbl == nil {
		return
	}
	row, ok := focusedRecordRow(tm)
	if !ok || row.Draft || row.ID == "" {
		return
	}
	refID := data.RefText(core.Ref{Kind: kind, ID: row.ID})
	if selectRow(tbl, refID) {
		a.trees.indexRowID[id] = refID
	}
}

// indexTreeView is an index table drawn as its noun's tree, in a panel named
// panelID.
func (a *App) indexTreeView(id, kind, panelID string) ui.ViewNode {
	tbl := a.records(id, kind)
	tm := a.trees.indexModel(id)
	csActive := a.isCleanSlateActive(kind, id)

	a.syncTableSelectionIntoIndexTree(id, kind, tbl, tm, csActive)
	schema, _ := a.syncTreeModel(tm, kind, id)
	a.registerIndexTreeFilterable(id, kind, tm)
	a.syncIndexTreeSelectionIntoTable(id, kind, tbl, tm)

	extra := append([]ui.Badge{{Text: "tree", Tone: "accent"}}, a.focusOutlineBadges(kind)...)
	extra = append(extra, a.outlineViewBadgesFor(id, tm)...)
	if csActive {
		extra = append(extra, ui.Badge{Text: "clean slate", Tone: "accent"})
	}
	if a.treeShowArchived(id) {
		extra = append(extra, ui.Badge{Text: "archived", Tone: "muted"})
	}
	panel := views.TreeViewWith(schema, tm, panelID, id, views.ScopeIndex, a.stickyTreeBreadcrumbsEnabled(), extra...)
	panel.Facts["cleanSlate"] = csActive
	a.applyOutlineViewFacts(&panel, id)
	a.attachOutlineSuggestions(&panel, tm, kind, id)
	return panel
}

func (a *App) indexTreeMove(id, kind string, c core.Command) {
	tm := a.trees.indexModel(id)
	a.syncTreeModel(tm, kind, id)
	tm.HandleCommand(c)
	a.saveTreeFolded(kind, id, tm)
	a.syncIndexTreeToTable(id, kind, tm)
}

// workLayoutToggle flips the page's noun index between tree and table layout
// for hierarchical nouns (g t), keeping the focused record across the switch.
func (a *App) workLayoutToggle(s core.State, _ core.Command) core.StepResult {
	id, kind, ok := a.activeIndexTable(s, nil)
	if !ok {
		a.say("this page has no noun index to switch between tree and table")
		return core.Next(s)
	}
	schema := a.schema(kind)
	nounLabel := workNounLabel(schema, kind)
	if schema.EffectiveHierarchy() == nil {
		a.say("%s has no hierarchy to display as a tree", nounLabel)
		return core.Next(s)
	}
	if a.workLayoutFor(kind) == WorkTasksLayoutTree {
		a.showIndexAsTable(id, kind, a.trees.indexModel(id).SelectedID)
		a.say("%s: table view · g t switches to tree", nounLabel)
		return core.Next(s)
	}
	a.showIndexAsTree(id, kind, a.indexTableSelection(id, kind))
	a.say("%s: tree view · g t switches to table", nounLabel)
	return core.Next(s)
}

// showIndexAsTable switches kind's indexes to table layout with selID (a
// record of the tree) selected in the table id.
func (a *App) showIndexAsTable(id, kind, selID string) {
	a.trees.layoutOverride[kind] = WorkTasksLayoutTable
	a.selectIndexRecord(id, kind, a.records(id, kind), selID)
}

// selectIndexRecord selects the record selID of kind in the index table.
func (a *App) selectIndexRecord(id, kind string, tbl *table.Model, selID string) {
	if selID == "" {
		return
	}
	refID := data.RefText(core.Ref{Kind: kind, ID: selID})
	if selectRow(tbl, refID) {
		a.trees.indexRowID[id] = refID
	}
}

// indexTableSelection is the record of kind focused in the index table.
func (a *App) indexTableSelection(id, kind string) string {
	if tbl := a.nav.tables[id]; tbl != nil {
		if row, ok := tbl.FocusedRow(); ok && row.Ref != nil && row.Ref.Kind == kind {
			return row.Ref.ID
		}
	}
	return ""
}

// showIndexAsTree switches kind's indexes to tree layout with selID (a
// record of the table) revealed in the tree of the index table id.
func (a *App) showIndexAsTree(id, kind, selID string) {
	a.trees.layoutOverride[kind] = WorkTasksLayoutTree
	tm := a.trees.indexModel(id)
	a.syncTreeModel(tm, kind, id)
	if selID != "" {
		revealTreeRecord(tm, selID)
		a.trees.folded[kind] = tm.Folded
		a.syncIndexTreeToTable(id, kind, tm)
	}
}

func workNounLabel(schema data.Schema, kind string) string {
	if label := strings.ToLower(schema.Plural); label != "" {
		return label
	}
	return kind
}

// registerTreeTargets registers the trees the app keeps a model for: the
// page's noun index while it shows as a tree, the project outline, the
// Features trees and the project section trees. Each syncs its model from
// the store, moves it and keeps its folds; column moves are left to the page.
func (a *App) registerTreeTargets(s core.State, root ui.ViewNode, reg *traits.TargetRegistry) {
	register := func(id string, move func(s core.State, c core.Command) bool) {
		reg.Register(id, a.stateTarget(func(s core.State, c core.Command) (core.StepResult, bool) {
			if horizontal(c) || !move(s, c) {
				return core.StepResult{}, false
			}
			a.syncVisualStatus(s)
			return core.Next(s), true
		}))
	}
	if id, kind, ok := a.indexTreeIn(s, &root); ok {
		register(id, func(_ core.State, c core.Command) bool { a.indexTreeMove(id, kind, c); return true })
	}
	register(projectOutlineTree, func(s core.State, c core.Command) bool {
		if !a.inProjectOutlineTree(&s) {
			return false
		}
		a.projectOutlineTreeMove(s, c)
		return true
	})
	for _, id := range []string{views.FeaturesNavTreeID, featuresOutlineTree, featuresCaptureTree} {
		register(id, a.handleFeaturesTreeMotion)
	}
	if focus := s.ActiveFrame().FocusID; focus != "" {
		if _, ok := a.projectSectionTree(focus); ok {
			register(focus, a.handleProjectTreeMotion)
		}
	}
}
