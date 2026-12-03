package app

import (
	"slices"

	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
	"ofam.dev/ochazuke/widgets/tree"
)

// routeFocus is what a route selects on the page it opened: the expanded
// focusRef text (empty selects nothing), the record ref it names (the
// subject's own ref when the text is not a ref) and a title for the status
// line.
type routeFocus struct {
	text  string
	ref   core.Ref
	isRef bool
	title string
}

// revealRoute selects the route's focus on the page s shows, reading the
// rendered view (data) for where it is: a node whose id is the focus text is
// focused (or its first focusable descendant: a section's first row); otherwise the table or tree row whose Ref is the focus ref is
// selected (the route's component first, then every table and tree in drawing
// order) and its container focused. A filter that hides the row is cleared
// (routes.revealClearsFilter) and the search retried; then any other
// focusable node about the record (a card) is focused. A miss focuses the
// container and says so: the router never refuses.
func (a *App) revealRoute(s core.State, f routeFocus, r routes.Route) core.State {
	if f.text == "" {
		return s
	}
	a.viewMemo.gen++
	root := a.View(s)
	if n := root.Find(f.text); n != nil {
		if id, ok := firstFocusable(*n); ok {
			return withFocus(s, id)
		}
	}
	if !f.isRef {
		a.say("%s is not on this page", f.title)
		return s
	}
	containers := revealContainers(root, r.Component)
	if id, ok := a.revealIn(containers, f.ref, false); ok {
		return withFocus(s, id)
	}
	if a.settingBool(SetRoutesRevealClearsFilter) {
		if id, ok := a.revealIn(containers, f.ref, true); ok {
			return withFocus(s, id)
		}
	}
	if id, ok := revealNodeByRef(root, f.ref); ok {
		return withFocus(s, id)
	}
	a.say("%s is not on this page", f.title)
	if len(containers) > 0 {
		return withFocus(s, containers[0])
	}
	return s
}

// firstFocusable is n's ID when n takes the focus, else its first focusable
// descendant's in drawing order (a section whose rows take the focus).
func firstFocusable(n ui.ViewNode) (string, bool) {
	if n.Focusable && n.ID != "" {
		return n.ID, true
	}
	for _, ch := range n.Children {
		if id, ok := firstFocusable(ch); ok {
			return id, true
		}
	}
	return "", false
}

// revealContainers lists the focusable tables and trees drawn on the page, in
// drawing order, with the route's component (a data string) moved first.
func revealContainers(root ui.ViewNode, component string) []string {
	var out []string
	var walk func(n ui.ViewNode)
	walk = func(n ui.ViewNode) {
		if n.Focusable && n.ID != "" && (n.Kind == ui.KindTable || n.Kind == ui.KindTree) {
			out = append(out, n.ID)
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)
	if i := slices.Index(out, component); i > 0 {
		out = slices.Insert(slices.Delete(out, i, i+1), 0, component)
	}
	return out
}

// revealNodeByRef finds a focusable node other than a table or tree (a card)
// that is about ref.
func revealNodeByRef(root ui.ViewNode, ref core.Ref) (string, bool) {
	if root.Focusable && root.ID != "" && root.Ref != nil && *root.Ref == ref && root.Kind != ui.KindTable && root.Kind != ui.KindTree {
		return root.ID, true
	}
	for _, ch := range root.Children {
		if id, ok := revealNodeByRef(ch, ref); ok {
			return id, true
		}
	}
	return "", false
}

// revealIn selects ref in the first container that lists it and returns that
// container's id. With clearFilter, a filtered container is cleared first.
func (a *App) revealIn(containers []string, ref core.Ref, clearFilter bool) (string, bool) {
	for _, id := range containers {
		tbl, tm := a.revealModel(id)
		if clearFilter {
			clearRevealFilter(tbl, tm)
		}
		if selectTableRef(tbl, ref) || selectTreeRef(tm, ref) {
			return id, true
		}
	}
	return "", false
}

// revealModel is the table or tree model behind a drawn container id.
func (a *App) revealModel(id string) (*table.Model, *tree.Model) {
	switch f := a.filterRegistry().Get(id).(type) {
	case *tree.Model:
		return nil, f
	case tableFieldFilterable:
		return f.tbl, nil
	case lazyTableFilterable:
		if tbl := f.existing(); tbl != nil {
			return tbl, nil
		}
	}
	if tbl := a.nav.tables[id]; tbl != nil {
		return tbl, nil
	}
	pc := a.projectCtrl()
	if tbl := pc.tables[id]; tbl != nil {
		return tbl, nil
	}
	return nil, pc.trees[id]
}

func clearRevealFilter(tbl *table.Model, tm *tree.Model) {
	if tbl != nil && tbl.IsFiltered() {
		tbl.Filter("", tbl.FilterMode())
	}
	if tm != nil && tm.IsFiltered() {
		tm.Filter("", tm.FilterMode())
	}
}

// selectTableRef selects the shown row whose Ref is ref.
func selectTableRef(tbl *table.Model, ref core.Ref) bool {
	if tbl == nil {
		return false
	}
	for i, it := range tbl.Items() {
		if !it.Header && it.Row.Ref != nil && *it.Row.Ref == ref {
			tbl.SelectedIdx = i
			tbl.Focused()
			return true
		}
	}
	return false
}

// selectTreeRef selects the node whose Ref is ref: a shown node, else (when no
// filter hides it) a node under folded ancestors, unfolded.
func selectTreeRef(tm *tree.Model, ref core.Ref) bool {
	if tm == nil {
		return false
	}
	for _, row := range tm.Flatten() {
		if !row.Draft && row.Node.Ref != nil && *row.Node.Ref == ref {
			return tm.Select(row.ID)
		}
	}
	if tm.IsFiltered() {
		return false
	}
	id, ok := treeNodeIDByRef(tm.Nodes, ref)
	return ok && revealTreeRecord(tm, id)
}

func treeNodeIDByRef(nodes []tree.Node, ref core.Ref) (string, bool) {
	for _, n := range nodes {
		if n.Ref != nil && *n.Ref == ref {
			return n.ID, true
		}
		if id, ok := treeNodeIDByRef(n.Children, ref); ok {
			return id, true
		}
	}
	return "", false
}
