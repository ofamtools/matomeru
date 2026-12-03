package app

import (
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

// canvasRowCount is the number of rows of a canvas table or items of a tree.
func canvasRowCount(node *ui.ViewNode) int {
	if node.Facts["canvasTree"] == true {
		return canvasTreeItemsLen(node)
	}
	return canvasRowsLen(node)
}

// canvasRowMotion moves the highlighted row of a canvas table or tree for a
// vertical motion, revealing it in the page. It returns (result, false) for
// an empty widget, which leaves the motion to the page.
func (a *App) canvasRowMotion(s core.State, c core.Command, pageID, focusID string, node *ui.ViewNode) (core.StepResult, bool) {
	count := canvasRowCount(node)
	if count <= 0 {
		return core.Next(s), false
	}
	ws := a.canvasWidgetStateFor(pageID, focusID)
	cur := min(max(ws.row, 0), count-1)
	row, left := a.canvasRowTarget(s, c, pageID, focusID, cur, count)
	if left != nil {
		return *left, true // the motion left the widget for its neighbour
	}
	ws.row = row
	ws.activeLink = 0
	if c.ID != "motion.scroll.down" && c.ID != "motion.scroll.up" {
		a.canvasRevealNodeLine(s, pageID, focusID, ws.row+2)
	}
	if links := ui.NodeLinks(node, ws.row); len(links) > 0 {
		a.canvasSayInlineLink(links, 0)
	} else {
		ws.activeLink = -1
		a.say("row %d/%d · enter inspects · y yanks · tab next block", ws.row+1, count)
	}
	return core.Next(s), true
}

// canvasRowTarget is the row a vertical motion lands on from row cur of
// count. When j or k leaves the first or last row it returns the move to the
// neighbouring widget (or a no-op at the page's edge) instead.
func (a *App) canvasRowTarget(s core.State, c core.Command, pageID, focusID string, cur, count int) (int, *core.StepResult) {
	times := max(c.Times(), 1)
	switch c.ID {
	case "motion.down":
		if cur >= count-1 {
			return cur, a.canvasLeaveWidget(s, pageID, focusID, 1)
		}
		return min(count-1, cur+times), nil
	case "motion.up":
		if cur <= 0 {
			return cur, a.canvasLeaveWidget(s, pageID, focusID, -1)
		}
		return max(0, cur-times), nil
	case "motion.top":
		return 0, nil
	case "motion.bottom":
		return count - 1, nil
	case "motion.scroll.down", "motion.scroll.up":
		return a.canvasRowScroll(s, c, pageID, focusID, cur, count), nil
	}
	return a.canvasRowViewportStep(s, c, cur, count), nil // half page, page
}

// canvasLeaveWidget focuses the widget drawn next (dir 1) or before (dir -1)
// the focused one, scrolling the page to it; with none the page stays.
func (a *App) canvasLeaveWidget(s core.State, pageID, focusID string, dir int) *core.StepResult {
	res := core.Next(s)
	if id, ok := a.canvasAdjacentWidget(s, focusID, dir); ok && a.scrollPageReveal(s, pageID, id) {
		res = core.Next(withFocus(s, id))
	}
	return &res
}

func (a *App) canvasRowMotionsEnabled() bool {
	return a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetCanvasRowMotions, true)
}

// canvasViewportMotion reports whether id is one of the viewport motions
// the row motions setting adds to a canvas table (j, k, gg and G are always
// row motions).
func canvasViewportMotion(id string) bool {
	switch id {
	case "motion.half.down", "motion.half.up", "motion.page.down", "motion.page.up",
		"motion.scroll.down", "motion.scroll.up":
		return true
	}
	return false
}

// canvasRowViewportStep moves the row of a count-row canvas widget at row
// cur by half a view or a page, with traits.ViewportStep over the page's
// scroll region height (the widget is drawn in full inside that region).
func (a *App) canvasRowViewportStep(s core.State, c core.Command, cur, count int) int {
	h := scrollFallbackViewH
	if info, ok := s.Layout.Scrolls[views.PageScrollID]; ok && info.ViewH > 0 {
		h = info.ViewH
	}
	cfg := traits.ViewportConfig{ScrollOff: a.scrollOff(), PageOverlap: scrollPageOverlap}
	next, _, _ := traits.ViewportStep(traits.ViewportState{Cursor: cur, Total: count, Height: h}, cfg, c)
	return next.Cursor
}

// canvasRowScroll scrolls the page by the command's lines (ctrl+e, ctrl+y)
// and moves the row of the widget nodeID only when it would leave the view,
// the way Vim keeps the cursor on screen.
func (a *App) canvasRowScroll(s core.State, c core.Command, pageID, nodeID string, cur, count int) int {
	info, hasInfo := s.Layout.Scrolls[views.PageScrollID]
	next, _, _ := traits.ScrollStep(scrollStateFromInfo(a.pageScrollOffset(pageID), info, hasInfo), a.scrollConfig(), c)
	a.setPageScrollOffset(pageID, next.OffsetY)
	baseY, ok := info.ChildY[nodeID]
	if !hasInfo || !ok {
		return cur
	}
	pad := min(a.scrollOff(), max(0, (info.ViewH-1)/2))
	first := next.OffsetY + pad - (baseY + 2) // first row whose line is inside the margin
	last := next.OffsetY + info.ViewH - 1 - pad - (baseY + 2)
	return min(max(cur, first, 0), max(min(last, count-1), 0))
}
