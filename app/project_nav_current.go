package app

import (
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// projectNavCurrent identifies the record the Project Portal content panel
// shows. resolveProjectContent returns it together with the body it builds,
// so the left nav's "current" mark and the content panel read one source and
// cannot disagree.
type projectNavCurrent struct {
	FocusID string    // the nav row the content was opened from, when there is one
	Ref     *core.Ref // the record shown, when it is a record
	Section string    // the nav section that lists it
	NodeID  string    // its row ID inside Section
	Label   string
}

func (c projectNavCurrent) empty() bool { return c.FocusID == "" && c.Ref == nil }

func projectNavCurrentOf(t projectNavTarget) projectNavCurrent {
	return projectNavCurrent{FocusID: t.FocusID, Ref: t.Ref, Section: t.Section, NodeID: t.NodeID, Label: t.Label}
}

func projectNavCurrentRecord(section string, ref core.Ref) projectNavCurrent {
	return projectNavCurrent{Ref: &ref, Section: section, NodeID: ref.ID}
}

// projectNavRevealCurrentEnabled reports projects.navRevealCurrent: whether
// the nav reveals the current row when its section is folded or the row sits
// outside a capped section's shown rows.
func (a *App) projectNavRevealCurrentEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetProjectsNavRevealCurrent, true)
}

// resolveProjectContent picks what the Project Portal content panel shows,
// in priority order: an embedded child pane, the focused nav row (a live
// preview), the nav item locked open, a by-pane section, else the active
// section (with its open page, if any). It returns the body, whether it is a
// child pane, and the record shown.
func (a *App) resolveProjectContent(s core.State, ws projectWorkspaceData, activeKey, focusID string) (ui.ViewNode, bool, projectNavCurrent) {
	pc := a.projectCtrl()
	projKey := ws.projectKey
	if body, cur, ok := a.projectChildPaneContent(s, projKey); ok {
		return body, true, cur
	}
	if strings.HasPrefix(focusID, projectNavNodePrefix) {
		body, cur := a.projectNavFocusContent(s, ws, activeKey, focusID)
		return body, false, cur
	}
	if locked := pc.activeNavItem(projKey); locked != nil {
		resolved := *locked
		if fresh, ok := pc.navTarget(projKey, locked.FocusID); ok {
			resolved = fresh
		}
		return a.buildProjectNavItemBody(s, ws, resolved, false), false, projectNavCurrentOf(resolved)
	}
	if isByPaneSectionFocus(focusID) {
		if target, ok := pc.navTarget(projKey, focusID); ok {
			return a.buildProjectNavItemBody(s, ws, target, true), false, projectNavCurrentOf(target)
		}
	}
	cur := projectNavCurrent{}
	if pageID := pc.openPageID(projKey); activeKey == "pages" && pageID != "" {
		cur = projectNavCurrentRecord("pages", core.Ref{Kind: data.KindPage, ID: pageID})
	}
	return a.buildProjectSectionBody(s, ws, activeKey), false, cur
}

// projectChildPaneContent is the embedded child pane the content panel
// shows, when the child pane view is on and the project has one; a child
// pane that no longer exists is forgotten.
func (a *App) projectChildPaneContent(s core.State, projKey string) (ui.ViewNode, projectNavCurrent, bool) {
	if !a.projectChildPaneViewEnabled() {
		return ui.ViewNode{}, projectNavCurrent{}, false
	}
	childPaneID := a.activeChildPaneID(s)
	if childPaneID == "" {
		return ui.ViewNode{}, projectNavCurrent{}, false
	}
	ref := core.Ref{Kind: data.KindPane, ID: childPaneID}
	if childPane, err := a.Store.Get(ref); err == nil && childPane != nil {
		return a.buildPaneSiteNode(s, *childPane, true), projectNavCurrentRecord("panes", ref), true
	}
	if pc := a.projectCtrl(); pc.childPaneByProject != nil {
		delete(pc.childPaneByProject, projKey)
	}
	return ui.ViewNode{}, projectNavCurrent{}, false
}

// projectNavFocusContent previews the focused nav node: its task preselect
// body or its item body, else the active section when the node is unknown.
func (a *App) projectNavFocusContent(s core.State, ws projectWorkspaceData, activeKey, focusID string) (ui.ViewNode, projectNavCurrent) {
	target, ok := a.projectCtrl().navTarget(ws.projectKey, focusID)
	switch {
	case ok && a.projectNavPreselectsTask(target):
		return a.projectNavTaskPreselectBody(s, ws, target), projectNavCurrentOf(target)
	case ok:
		return a.buildProjectNavItemBody(s, ws, target, true), projectNavCurrentOf(target)
	}
	return a.buildProjectSectionBody(s, ws, activeKey), projectNavCurrent{}
}

// markProjectNavCurrent marks exactly one nav row as the record the content
// shows: the row it was opened from, else the first row (section or node, in
// drawing order) holding the same record, else (projects.navRevealCurrent on
// and the nav tree on) a row revealed under its section, else the header of
// the section that lists it. items is the per-render clone the builders
// return, so it is changed in place.
func (a *App) markProjectNavCurrent(items []views.ProjectNavSection, ws projectWorkspaceData, cur projectNavCurrent) {
	if cur.empty() {
		return
	}
	if cur.FocusID != "" && markProjectNavCurrentWhere(items, func(focusID string, _ *core.Ref) bool { return focusID == cur.FocusID }) {
		return
	}
	if cur.Ref != nil && markProjectNavCurrentWhere(items, func(_ string, ref *core.Ref) bool { return ref != nil && *ref == *cur.Ref }) {
		return
	}
	for i := range items {
		if items[i].Key != cur.Section {
			continue
		}
		if a.projectNavRevealCurrentEnabled() && a.projectNavTreeEnabled() {
			if node, ok := a.projectNavRevealedNode(ws, cur); ok {
				items[i].Children = append([]views.ProjectNavNode{node}, items[i].Children...)
				return
			}
		}
		items[i].Current = true
		return
	}
}

// markProjectNavCurrentWhere sets Current on the first section or node, in
// drawing order, that match accepts, and reports whether one did.
func markProjectNavCurrentWhere(items []views.ProjectNavSection, match func(focusID string, ref *core.Ref) bool) bool {
	var walk func(nodes []views.ProjectNavNode) bool
	walk = func(nodes []views.ProjectNavNode) bool {
		for i := range nodes {
			if match(projectNavNodePrefix+nodes[i].Section+"."+nodes[i].ID, nodes[i].Ref) {
				nodes[i].Current = true
				return true
			}
			if walk(nodes[i].Children) {
				return true
			}
		}
		return false
	}
	for i := range items {
		if match(projectNavPrefix+items[i].Key, items[i].Ref) {
			items[i].Current = true
			return true
		}
		if walk(items[i].Children) {
			return true
		}
	}
	return false
}

// projectNavRevealedNode builds the nav row for a current record its section
// does not draw (folded, or a child under a folded parent), the way an unread
// row peeks under a folded header, and registers it so the cursor can land
// on it and open it.
func (a *App) projectNavRevealedNode(ws projectWorkspaceData, cur projectNavCurrent) (views.ProjectNavNode, bool) {
	if cur.Section == "" || cur.NodeID == "" {
		return views.ProjectNavNode{}, false
	}
	node := views.ProjectNavNode{ID: cur.NodeID, Section: cur.Section, Label: cur.Label, Current: true, Peeked: true, Facts: map[string]any{"navRevealed": true}}
	if cur.Ref != nil {
		ref := *cur.Ref
		node.Ref = &ref
		if rec, err := a.Store.Get(ref); err == nil && rec != nil {
			schema := a.schema(rec.Kind)
			if node.Label == "" {
				node.Label = strings.TrimSpace(views.Title(schema, *rec))
			}
			node.Icon = views.ResolveRecordStyle(schema, *rec, a.styleOptions()).Icon
			node.Facts = a.projectNavRecordFacts(schema, *rec)
			node.Facts["navRevealed"] = true
		}
	}
	if node.Label == "" {
		node.Label = cur.NodeID
	}
	a.projectCtrl().registerNavTarget(ws.projectKey, projectNavTarget{
		FocusID:       projectNavNodePrefix + cur.Section + "." + cur.NodeID,
		Section:       cur.Section,
		NodeID:        cur.NodeID,
		ParentFocusID: projectNavPrefix + cur.Section,
		Label:         node.Label,
		Ref:           node.Ref,
	})
	return node, true
}
