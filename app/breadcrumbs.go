package app

import "ofam.dev/ochazuke/ui"

// Breadcrumb trails: a region that swaps its content as the user drills in
// states where it stands as a trail (ochazuke ui.Crumb, the node's "trail"
// prop); ochazuke draws every trail in one place and trail.to runs a crumb's
// verb. These settings choose how the renderer draws them.
const (
	// SetBreadcrumbs places trails: header (a line at the top of the
	// region), title (its frame title) or off (no trail is drawn; trail.to
	// still works).
	SetBreadcrumbs = "ui.breadcrumbs"
	// SetBreadcrumbSeparator is the text between crumbs.
	SetBreadcrumbSeparator = "ui.breadcrumbSeparator"
)

// trailOptions reads the breadcrumb settings.
func (a *App) trailOptions() ui.TrailOptions {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return ui.TrailOptions{}
	}
	return ui.TrailOptions{
		Placement: a.cfg.Settings.String(SetBreadcrumbs, ui.TrailHeader),
		Separator: a.cfg.Settings.String(SetBreadcrumbSeparator, ui.DefaultTrailSeparator),
	}
}

// historyTrail is the trail of a Show history (the Work space's, a view
// tab's): the noun's plural, then the record of every entry up to pos,
// labelled with the record's title. Each crumb goes back with history.back
// (scope work) and the count of steps to it: the root is one step before
// the first record, where history.back from it leads.
func (a *App) historyTrail(rootKind string, entries []historyEntry, pos int) []ui.Crumb {
	if pos < 0 || pos >= len(entries) {
		return nil
	}
	back := func(steps int) (string, map[string]any, int) {
		return CmdHistoryBack, map[string]any{"scope": "work"}, steps
	}
	root := ui.Crumb{Label: a.schema(rootKind).Plural}
	root.Command, root.Args, root.Count = back(pos + 1)
	out := []ui.Crumb{root}
	for i, h := range entries[:pos+1] {
		ref := h.ref
		c := ui.Crumb{Label: a.title(ref), Icon: a.schema(ref.Kind).Icon, Ref: &ref}
		if i < pos {
			c.Command, c.Args, c.Count = back(pos - i)
		}
		out = append(out, c)
	}
	return out
}

// trailRegion wraps body in a region node that states trail.
func trailRegion(id string, trail []ui.Crumb, body ui.ViewNode) ui.ViewNode {
	n := ui.ViewNode{ID: id, Kind: ui.KindVStack, Children: []ui.ViewNode{body}}
	n.SetTrail(trail)
	return n
}
