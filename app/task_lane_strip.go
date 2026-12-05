package app

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/tree"
)

// recordLanes are the top-level lanes working on a record (child lanes
// nested), oldest first. They do not depend on the Extras drawer's settings.
func (a *App) recordLanes(ref core.Ref) []data.WorkExtraLane {
	return data.LanesOf(a.workExtras(), ref)
}

// laneStripLanes are the lanes a record's strip draws: none with
// work.taskLaneStrip off.
func (a *App) laneStripLanes(ref core.Ref) []data.WorkExtraLane {
	if !a.workTaskLaneStripEnabled() {
		return nil
	}
	return a.recordLanes(ref)
}

// applyTaskLaneStrip adds the lane strip under a record's tree row and its
// facts. The row's Label stays the title; the strip is a second line of its
// LabelRuns.
func (a *App) applyTaskLaneStrip(ref core.Ref, nd *tree.Node) {
	if nd == nil {
		return
	}
	if nd.Facts == nil {
		nd.Facts = map[string]any{}
	}
	if _, done := nd.Facts["hasTaskLaneStrip"]; done {
		return
	}
	lanes := a.laneStripLanes(ref)
	nd.Facts["taskLaneRootCount"] = len(a.recordLanes(ref))
	nd.Facts["hasTaskLaneStrip"] = len(lanes) > 0
	nd.LabelRuns = views.AppendTaskLaneStripRuns(nd.LabelRuns, nd.Label, a.outlineMarkdownMode() != OutlineMarkdownOff, lanes)
}

// applyTaskLaneStripsToTreeNodes adds the lane strip to every record row of
// a built tree (a row whose ID is its record's; a record's detail rows are
// not).
func (a *App) applyTaskLaneStripsToTreeNodes(nodes []tree.Node) {
	for i := range nodes {
		nd := &nodes[i]
		if nd.Ref != nil && nd.ID == nd.Ref.ID {
			a.applyTaskLaneStrip(*nd.Ref, nd)
		}
		a.applyTaskLaneStripsToTreeNodes(nd.Children)
	}
}

// taskLaneStripCacheKey is the part of a cached view's key that follows
// work.taskLaneStrip.
func (a *App) taskLaneStripCacheKey() string {
	if a.workTaskLaneStripEnabled() {
		return "|laneStrip"
	}
	return ""
}
