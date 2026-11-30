package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

var projectWorkNavDef = projectNavDef{Key: projectWorkSection, Label: "Work", Icon: "☐", Group: "Core"}

// unifyWorkNavDefs is the Project Portal nav list under ui.unifiedWorkNav.
// On, the sections the Work entry shows as views (Tasks, Lanes, Queues,
// Threads) collapse into one Work entry at the Tasks position (or, when
// Tasks is not listed, where the first of them stood). Off, defs is returned
// unchanged. A section named in keep stays in the nav beside Work, with its
// own rows, counts and unread marks; selecting it still opens its Work view.
func unifyWorkNavDefs(defs []projectNavDef, unified bool, keep ...string) []projectNavDef {
	if !unified {
		return defs
	}
	replaced := func(key string) bool {
		section, _ := routeWorkSectionKey(true, key, "")
		return section != key && !slices.Contains(keep, key)
	}
	at := slices.IndexFunc(defs, func(d projectNavDef) bool { return d.Key == workViewSpecs[0].Routes[0] })
	if at < 0 {
		at = slices.IndexFunc(defs, func(d projectNavDef) bool { return replaced(d.Key) })
	}
	if at < 0 {
		return defs
	}
	out := make([]projectNavDef, 0, len(defs))
	for i, d := range defs {
		if i == at {
			work := projectWorkNavDef
			work.Group = d.Group
			out = append(out, work)
			continue
		}
		if !replaced(d.Key) {
			out = append(out, d)
		}
	}
	return out
}

// projectNavSectionDefs is the nav list the Project Portal draws: the
// configured sections, unified into one Work entry unless the owner opted
// out.
func (a *App) projectNavSectionDefs() []projectNavDef {
	return unifyWorkNavDefs(a.projectNavConfiguredSectionDefs(), a.unifiedWorkNavEnabled(), a.workNavKeptSections()...)
}

// workNavKeptSections are the replaced sections that keep their own nav row
// under the unified nav: Lanes, unless work.navLanes is off. Per-lane unread
// dots, progress, mark-read and previews all live on that row's children.
func (a *App) workNavKeptSections() []string {
	if !a.workNavLanes() {
		return nil
	}
	return lookupWorkView(WorkViewLanes).Routes
}

// projectWorkNavNodes are the Work entry's nav children: the project's
// tasks, as the Tasks entry lists them, re-parented onto the Work row.
func (a *App) projectWorkNavNodes(ws projectWorkspaceData, focusID, lockedFocus string, expanded, allowPeek bool) ([]views.ProjectNavNode, int) {
	nodes, unread := a.projectTaskNavNodes(ws, focusID, lockedFocus, expanded, allowPeek)
	a.projectCtrl().retargetWorkNavParents(ws.projectKey)
	return nodes, unread
}

// retargetWorkNavParents points the task rows registered under the old Tasks
// row at the Work row, so stepping out of a child lands on a row that exists.
func (pc *ProjectController) retargetWorkNavParents(projKey string) {
	oldParent := projectNavPrefix + workViewSpecs[0].Routes[0]
	for id, target := range pc.navTargets[projKey] {
		if target.ParentFocusID == oldParent {
			target.ParentFocusID = projectNavPrefix + projectWorkSection
			pc.navTargets[projKey][id] = target
		}
	}
}

// unifyWorkNavSections is unifyWorkNavDefs for the by-pane nav, whose
// project-level rows are built rather than listed: the Tasks row becomes the
// Work row, and the replaced rows that hold no children of their own
// (Queues, Threads) drop out. Lanes stays or goes with work.navLanes. Off,
// sections is returned unchanged.
func (a *App) unifyWorkNavSections(ws projectWorkspaceData, activeKey string, sections []views.ProjectNavSection) []views.ProjectNavSection {
	if !a.unifiedWorkNavEnabled() {
		return sections
	}
	out := make([]views.ProjectNavSection, 0, len(sections))
	keep, lanes := a.workNavKeptSections(), lookupWorkView(WorkViewLanes).Routes
	for _, sec := range sections {
		section, _ := routeWorkSectionKey(true, sec.Key, "")
		switch {
		case slices.Contains(keep, sec.Key):
		case slices.Contains(lanes, sec.Key):
			continue
		case sec.Key == workViewSpecs[0].Routes[0]:
			sec.Key, sec.Label, sec.Icon = projectWorkSection, projectWorkNavDef.Label, projectWorkNavDef.Icon
			sec.Active = activeKey == projectWorkSection
			a.projectCtrl().retargetWorkNavParents(ws.projectKey)
		case section != sec.Key && len(sec.Children) == 0:
			continue
		}
		out = append(out, sec)
	}
	return out
}

// projectSectionWork is the Work section body: a tab strip over the body of
// the section the active view stands for.
func (a *App) projectSectionWork(s core.State, ws projectWorkspaceData) ui.ViewNode {
	view := lookupWorkView(a.workView(ws.projectKey))
	spec := views.WorkSectionSpec{
		ActiveView: view.ID,
		Body:       a.buildProjectSectionBody(s, ws, view.Section),
		Hint:       "alt+v view · alt+1-5 jump · g ? legend",
	}
	spec.NeedsMeStrip = a.workNeedsMeStrip(ws.projectID)
	for _, v := range workViewSpecs {
		spec.Tabs = append(spec.Tabs, views.WorkViewTab{ID: v.ID, Label: v.Label, Extra: v.Extra && !a.workShowExtraViews()})
	}
	if view.Outline {
		spec.Grouping = a.workGrouping(ws.projectKey)
		spec.GroupingLabel = workGroupingLabels[spec.Grouping]
		spec.Grouped = spec.Grouping != WorkGroupingProjectTree
		spec.Hint = "alt+v view · alt+1-5 jump · b group · g ? legend"
		// Key guards on the outline panel read the panel's facts, so the
		// focused row's "this is a virtual row" fact is lifted onto it.
		if row := spec.Body.Find(projectOutlineTree); row != nil {
			spec.Body.Facts = maps.Clone(spec.Body.Facts)
			if spec.Body.Facts == nil {
				spec.Body.Facts = map[string]any{}
			}
			spec.Body.Facts["workGroup"] = row.Facts["workGroup"] == true
			spec.Body.Facts["workHeader"] = row.Facts["workHeader"] == true
			spec.Body.Facts["workExtra"] = row.Facts["workExtra"] == true
		}
	}
	return views.WorkSectionView(spec)
}

// --- the grouped / active outline ---------------------------------------------------

// workOutlineNodes lays the project outline's built rows out for the Work
// section: filtered to active items in the Active view, then under the
// grouping's virtual headers. nodes is the outline's data (the project root
// and its items); built are the same rows as the tree draws them. The data
// tree is never changed, so every command still resolves an item's real
// parent and siblings. With the unified nav off, or in the plain project
// tree, built is returned as it is. A tree with no selection yet opens on
// its first item.
func (a *App) workOutlineNodes(tm *tree.Model, projectID, treeID string, nodes []data.TreeNode, built []tree.Node) []tree.Node {
	if !a.workOutlineApplies(treeID, nodes, built) {
		return built
	}
	view := lookupWorkView(a.workView(projectID))
	grouping := a.workGrouping(projectID)
	if !view.Outline || (!view.ActiveOnly && grouping == WorkGroupingProjectTree) {
		return built
	}
	items, contextOnly, ok := a.workOutlineItems(view, nodes[0].Children)
	if !ok {
		return built
	}
	groups := data.GroupWorkItems(items, grouping, a.workFeaturesOf(grouping), a.workQueueOf(grouping))
	byID := indexTreeNodes(built[0].Children, map[string]tree.Node{})
	isItem := markItemIDs(nodes[0].Children, map[string]bool{})

	root := built[0]
	root.Children = workGroupTreeNodes(groups, byID, isItem)
	if tm != nil && tm.SelectedID == "" {
		// Open on the first item, not on the header above it.
		tm.SelectedID = firstWorkItemID(groups)
	}
	out := []tree.Node{root}
	// The headers and aliases above are new rows, and grouping moved the
	// items: finish the gutter again so every row has the same columns.
	a.finishWorkGutters(out)
	if view.ActiveOnly {
		views.ApplyFilterViewStyling(out[0].Children, contextOnly, views.FilterViewStyleOptions{
			Filtered: true, DimAncestors: a.finalViewDimAncestorsEnabled(), RecordScope: data.KindTask,
		})
	}
	return out
}

// workOutlineApplies reports whether the Work section reshapes this tree:
// only the project outline, with the unified nav on, over one root.
func (a *App) workOutlineApplies(treeID string, nodes []data.TreeNode, built []tree.Node) bool {
	return treeID == projectOutlineTree && a.unifiedWorkNavEnabled() && len(nodes) == 1 && len(built) == 1 && a.Store != nil
}

// workOutlineItems is the items the Work outline shows: all of them, or in
// the Active view only the active ones plus their context-only ancestors.
// ok is false when the live lane states could not be read.
func (a *App) workOutlineItems(view workViewSpec, items []data.TreeNode) ([]data.TreeNode, map[string]bool, bool) {
	if !view.ActiveOnly {
		return items, nil, true
	}
	lanes, err := data.LiveLaneStatesByTask(a.Store)
	if err != nil {
		a.fail("work active view", err)
		return nil, nil, false
	}
	filtered := data.FilterTreeByPredicate(items, func(rec data.Record) bool {
		return data.IsActiveWorkItem(rec, lanes[rec.ID])
	})
	return data.FilteredToTreeNodes(filtered), data.CollectContextOnlyIDs(filtered), true
}

// indexTreeNodes adds every row of ns and its descendants to byID by ID.
func indexTreeNodes(ns []tree.Node, byID map[string]tree.Node) map[string]tree.Node {
	for _, nd := range ns {
		byID[nd.ID] = nd
		indexTreeNodes(nd.Children, byID)
	}
	return byID
}

// markItemIDs adds the record ID of every node in ns and its descendants.
func markItemIDs(ns []data.TreeNode, isItem map[string]bool) map[string]bool {
	for _, nd := range ns {
		isItem[nd.Record.ID] = true
		markItemIDs(nd.Children, isItem)
	}
	return isItem
}

func firstWorkItemID(groups []data.GroupNode) string {
	for _, g := range groups {
		if g.Kind == data.WorkGroupItem {
			return g.ID
		}
		if id := firstWorkItemID(g.Children); id != "" {
			return id
		}
	}
	return ""
}

// workGroupTreeNodes turns grouped rows into tree rows: an item is the row
// the outline already built for it, a header is a plain labelled row, and an
// alias repeats an item's row without its children.
func workGroupTreeNodes(groups []data.GroupNode, byID map[string]tree.Node, isItem map[string]bool) []tree.Node {
	out := make([]tree.Node, 0, len(groups))
	for _, g := range groups {
		switch g.Kind {
		case data.WorkGroupItem:
			nd, ok := byID[g.ItemID]
			if !ok {
				continue
			}
			nd.Children = workItemChildren(nd.Children, workGroupTreeNodes(g.Children, byID, isItem), isItem)
			out = append(out, nd)
		case data.WorkGroupAlias:
			nd, ok := byID[g.ItemID]
			if !ok {
				continue
			}
			nd.ID, nd.Children, nd.Tone = g.ID, nil, "muted"
			nd.Badges = append(slices.Clone(nd.Badges), ui.Badge{Text: "also here", Tone: "muted"})
			nd.Facts = workGroupFacts(nd.Facts, g)
			out = append(out, nd)
		default:
			out = append(out, tree.Node{
				ID: g.ID, Label: g.Title, Tone: workGroupTones[g.Kind],
				Badge: fmt.Sprintf("%d", g.Count), Facts: workGroupFacts(nil, g),
				SearchText: g.Title, Children: workGroupTreeNodes(g.Children, byID, isItem),
			})
		}
	}
	return out
}

// workItemChildren keeps an item's rows that are not items themselves (its
// inline note thread) where the outline drew them, and replaces its item
// children with the ones the grouping left beneath it.
func workItemChildren(built, grouped []tree.Node, isItem map[string]bool) []tree.Node {
	var out []tree.Node
	placed := false
	for _, child := range built {
		if !isItem[child.ID] {
			out = append(out, child)
			continue
		}
		if !placed {
			out, placed = append(out, grouped...), true
		}
	}
	if !placed {
		out = append(out, grouped...)
	}
	return out
}

var workGroupTones = map[string]string{
	data.WorkGroupDomain:   "accent",
	data.WorkGroupFeature:  "info",
	data.WorkGroupQueue:    "accent",
	data.WorkGroupUnsorted: "muted",
}

func workGroupFacts(base map[string]any, g data.GroupNode) map[string]any {
	facts := make(map[string]any, len(base)+2)
	for k, v := range base {
		facts[k] = v
	}
	facts["workGroup"] = true
	// An alias repeats a real item, so record keys still act on it; a header
	// names no record at all.
	facts["workHeader"] = g.Kind != data.WorkGroupAlias
	facts["workGroupKind"] = g.Kind
	return facts
}

func (a *App) workFeaturesOf(grouping string) func(data.Record) []data.WorkFeature {
	if grouping != WorkGroupingDomainFeature {
		return nil
	}
	byTask, err := data.WorkFeaturesByTask(a.Store)
	if err != nil {
		a.fail("work features", err)
	}
	return func(rec data.Record) []data.WorkFeature { return byTask[rec.ID] }
}

func (a *App) workQueueOf(grouping string) func(data.Record) string {
	if grouping != WorkGroupingQueue {
		return nil
	}
	titles := map[string]string{}
	if res, err := a.Store.Query(data.Query{Kind: data.KindQueue}); err == nil {
		schema := a.schema(data.KindQueue)
		for _, q := range res.Items {
			titles[q.ID] = views.Title(schema, q)
		}
	}
	return func(rec data.Record) string { return data.WorkQueueOf(rec, titles) }
}

// --- adding an item inside a group ------------------------------------------------

// workGroupAddTarget makes an inline add inside a grouped Work outline land
// on real records. The tree reports the virtual row the new line sits under
// or beside; this rewrites the result to the real parent (the project for a
// header, the item itself for an alias) and returns the group the line was
// typed in, so the new item can join it. Adding is never refused.
func (a *App) workGroupAddTarget(tm *tree.Model, res *tree.EditResult) data.GroupNode {
	if res == nil || a.trees == nil {
		return data.GroupNode{}
	}
	realID := func(id string) string {
		if g, ok := data.ParseWorkGroupID(id); ok {
			return g.ItemID
		}
		return id
	}
	res.BeforeID, res.AfterID = realID(res.BeforeID), realID(res.AfterID)
	group, ok := data.ParseWorkGroupID(res.ParentID)
	if !ok {
		return data.GroupNode{}
	}
	res.ParentID = group.ItemID
	if group.Kind != data.WorkGroupAlias {
		res.ParentID = a.trees.projectIDForModel(tm)
	}
	return group
}

// workGroupAdopt files a just-created item under the group it was typed in:
// a feature group relates it to the feature, a queue group names the queue.
func (a *App) workGroupAdopt(created *data.Record, group data.GroupNode) {
	if created == nil || a.Store == nil {
		return
	}
	switch {
	case group.Kind == data.WorkGroupFeature && group.FeatureID != "":
		_, _, err := a.Store.Relate(data.RelateInput{
			From: created.Ref(), Kind: data.RelFeature, To: core.Ref{Kind: data.KindConcept, ID: group.FeatureID},
		}, User)
		if err != nil {
			a.fail("add to feature", err)
		}
	case group.Kind == data.WorkGroupQueue && strings.TrimSpace(group.Queue) != "":
		_, _, err := a.Store.Patch(data.PatchInput{
			Ref: created.Ref(), Fields: map[string]any{data.FieldQueueName: group.Queue}, Summary: "queue " + group.Queue,
		}, User)
		if err != nil {
			a.fail("add to queue", err)
		}
	}
}
