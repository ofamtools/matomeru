package app

import (
	"slices"
	"strconv"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// The Show page's scroll containers (show.related, and show.props.scroll in
// classic layout) are followed by the renderer: it remembers each column's
// drawn offset and reveals the focused node with ui.scrolloff padding. The app
// only holds an explicit offset while the user scrolls with the scroll keys
// (showScrollMotion); a focus move drops it, so the renderer continues from
// where the column was drawn.

// showScrollSlot returns the explicit offset slot of one of the Show page's
// scroll containers, or nil for any other container.
func (a *App) showScrollSlot(scrollID string) **int {
	switch scrollID {
	case "show.related":
		return &a.nav.showRelatedOff
	case "show.props.scroll":
		return &a.nav.showPropsOff
	}
	return nil
}

// clearShowScroll drops both explicit Show offsets, handing the columns back
// to the renderer's focus follow. It reports whether anything was dropped.
func (a *App) clearShowScroll() bool {
	if a.nav.showRelatedOff == nil && a.nav.showPropsOff == nil {
		return false
	}
	a.nav.showRelatedOff, a.nav.showPropsOff = nil, nil
	return true
}

// showScrollOffsetText renders an explicit offset for the view memo key.
func showScrollOffsetText(off *int) string {
	if off == nil {
		return "-"
	}
	return strconv.Itoa(*off)
}

// setShowFold is the fold verbs on the Show page's empty-relations row: the
// show-empty toggle (open shows, close compacts).
func (a *App) setShowFold(s core.State, action string) core.StepResult {
	return a.setShowEmpty(s, action)
}

// showFoldToggle is show.fold.toggle: it shows or hides the record page's
// empty fields, record columns and empty relation sections together; its
// "to" argument (show, compact) sets the mode instead of toggling.
// On a relation row (or a record under one) it folds that row instead
// (show_relation_folds.go).
func (a *App) showFoldToggle(s core.State, c core.Command) core.StepResult {
	if res, ok := a.modalHandled(s, c); ok {
		return res // the record page modal folds its own relation rows and moves its own focus
	}
	if next, ok := a.relationFoldInFocus(s, c.Arg("to")); ok {
		return core.Next(next)
	}
	return a.setShowEmpty(s, c.Arg("to"))
}

func (a *App) showYank(s core.State, _ core.Command) core.StepResult {
	root := a.View(s)
	focusID := s.ActiveFrame().FocusID
	if n := root.Find(focusID); n != nil {
		if text, ok := n.Facts["copy"].(string); ok && text != "" {
			what, _ := n.Facts["label"].(string)
			if what == "" {
				what = "value"
			}
			a.yank(text, what)
			return core.Next(s)
		}
	}
	return a.yankPick(s, core.Command{})
}

func (a *App) showYankBody(s core.State, _ core.Command) core.StepResult {
	root := a.View(s)
	var bodies []string
	var walk func(n ui.ViewNode)
	walk = func(n ui.ViewNode) {
		if strings.HasPrefix(n.ID, "show.content.") && n.Scope == "show.content" {
			if raw, ok := n.Facts["copy"].(string); ok && strings.TrimSpace(raw) != "" {
				bodies = append(bodies, raw)
			}
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)
	if len(bodies) == 0 {
		a.say("no body content to yank")
		return core.Next(s)
	}
	a.yank(strings.Join(bodies, "\n\n"), "body")
	return core.Next(s)
}

// showRegionDelta is the step of each Show region verb.
var showRegionDelta = map[string]int{CmdShowRegionNext: 1, CmdShowRegionPrev: -1}

// showRegionJump moves the focus to the first focusable node of the next or
// previous Show region. An open modal that draws a Show page (the record
// page) moves its own focus (its OnCommand answers the verb).
func (a *App) showRegionJump(delta int) func(core.State, core.Command) core.StepResult {
	return func(s core.State, c core.Command) core.StepResult {
		if res, ok := a.modalHandled(s, c); ok {
			return res
		}
		target := nextShowRegion(a.View(s), s.ActiveFrame().FocusID, delta)
		if target == "" {
			return core.Next(s)
		}
		a.clearShowScroll()
		return core.Next(withFocus(s, target))
	}
}

// nextShowRegion is the first focusable node of the Show region delta steps
// from the one cur is in (the header, props, each content block,
// connections, timeline), or "" when the page has none. IDs are matched
// after a modal's prefix, so a Show page drawn in a modal counts too.
func nextShowRegion(root ui.ViewNode, cur string, delta int) string {
	var anchors []string
	var collect func(n ui.ViewNode)
	collect = func(n ui.ViewNode) {
		if !isShowRegion(n) {
			for _, ch := range n.Children {
				collect(ch)
			}
			return
		}
		if first := firstFocusableID(n); first != "" {
			anchors = append(anchors, first)
		}
	}
	collect(root)
	if len(anchors) == 0 {
		return ""
	}
	idx := max(slices.Index(anchors, cur), 0)
	return anchors[(idx+delta+len(anchors))%len(anchors)]
}

// showRegionIDs are the Show page's fixed regions; each content block
// (show.content.*, scoped show.content) is one too.
var showRegionIDs = []string{showHeader, "show.props", "show.connections", "show.timeline"}

// isShowRegion reports whether n starts a Show region, matching its ID after
// a modal's prefix.
func isShowRegion(n ui.ViewNode) bool {
	id := n.ID
	if strings.HasPrefix(id, "modal.") {
		_, id, _ = strings.Cut(id, "/")
	}
	return slices.Contains(showRegionIDs, id) || (strings.HasPrefix(id, "show.content.") && n.Scope == "show.content")
}
