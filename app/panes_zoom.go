package app

import (
	"slices"

	"ofam.dev/ochazuke/ui"
)

// zoomedFact marks a view whose surrounding chrome (rail, project nav, pages)
// was dropped for a zoomed pane.
const zoomedFact = "zoomed"

// zoomPaneSite collapses a pane site to its page alone: the Pages column is
// dropped and the page stays inside the pane's context chain. It reports
// false, leaving the node as it was, when node holds no pane site.
func zoomPaneSite(node *ui.ViewNode) bool {
	split, content := node.Find("site.pane"), node.Find("site.content")
	if split == nil || content == nil {
		return false
	}
	page := *content
	page.Badges = append(slices.Clone(page.Badges), ui.Badge{Text: "zoomed", Tone: "accent"})
	split.Kind, split.Ratio, split.Children = ui.KindVStack, 0, []ui.ViewNode{page}
	return true
}

// paneZoomed reports whether the pane zoom toggle is on.
func (a *App) paneZoomed() bool { return a.panes != nil && a.panes.zoom }

// siteZoomed reports whether site is drawn zoomed: a workspace that zoomed
// its own child pane says so in its facts, and a bare pane site is collapsed
// here.
func (a *App) siteZoomed(site *ui.ViewNode) bool {
	if !a.paneZoomed() {
		return false
	}
	if site.ID == "site" {
		return zoomPaneSite(site)
	}
	return site.Facts[zoomedFact] == true
}
