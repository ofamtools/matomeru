package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

// ModePage is the pane-locked reading and scrolling mode for non-screen
// ui.page views (analogous to ModeTerminal for live PTY panes).
const ModePage = "page"

// Commands for pane-locked ui.page reading and compact TOC groups.
const (
	CmdPageLeave      = "page.leave"
	CmdPageItemNext   = "page.item.next"
	CmdPageItemPrev   = "page.item.prev"
	CmdTOCGroupToggle = "site.toc.group.toggle"
)

func (a *App) activeSitePageID() string {
	if a.Shell != nil {
		return a.activeSitePageIDFor(a.Shell.State)
	}
	pane, ok := a.SelectedPane()
	if !ok {
		return ""
	}
	id := a.panes.activePage[pane.ID]
	if id == "" {
		return views.ScreenPageID
	}
	return id
}

func (a *App) activeSitePageIDFor(s core.State) string {
	if pid := a.activeProjectPageID(s); pid != "" {
		return pid
	}
	paneID := a.activePaneID(s)
	if paneID == "" {
		return ""
	}
	id := a.panes.activePage[paneID]
	if id == "" {
		return views.ScreenPageID
	}
	return id
}

func (a *App) pageScrollOffset(pageID string) int {
	if a.panes == nil || a.panes.pageScroll == nil || pageID == "" {
		return 0
	}
	return a.panes.pageScroll[pageID]
}

func (a *App) setPageScrollOffset(pageID string, offset int) {
	if a.panes == nil || pageID == "" {
		return
	}
	if a.panes.pageScroll == nil {
		a.panes.pageScroll = map[string]int{}
	}
	if offset < 0 {
		offset = 0
	}
	a.panes.pageScroll[pageID] = offset
}

// scrollPageReveal scrolls the page toward targetID under the shared scroll
// config and reports whether focus should move to the target now. Under the
// half-page long-jump policy a target that is completely off-screen only
// scrolls the page half a page toward it and returns false, so the caller
// keeps focus where it is until the target is in view.
func (a *App) scrollPageReveal(s core.State, pageID, targetID string) bool {
	if pageID == "" || targetID == "" {
		return true
	}
	info, ok := s.Layout.Scrolls[views.PageScrollID]
	if !ok {
		return true
	}
	span, ok := scrollSpanOf(info, targetID)
	if !ok {
		return true
	}
	st := scrollStateFromInfo(a.pageScrollOffset(pageID), info, true)
	res := traits.ScrollStepToward(st, a.scrollConfig(), span)
	a.setPageScrollOffset(pageID, res.State.OffsetY)
	return res.FocusTarget
}

// pageScrollAliases maps page-only motions onto the scroll trait's commands.
var pageScrollAliases = map[string]string{
	"motion.block.next": "motion.half.down",
	"motion.block.prev": "motion.half.up",
}

func (a *App) pageScrollMotion(s core.State, c core.Command) core.StepResult {
	if res, handled := a.canvasMotion(s, c); handled {
		return res
	}
	pageID := a.activeSitePageIDFor(s)
	if pageID == "" || pageID == views.ScreenPageID {
		return core.Next(s)
	}
	info, hasInfo := s.Layout.Scrolls[views.PageScrollID]
	if id, ok := pageScrollAliases[c.ID]; ok {
		c.ID = id
	}
	switch c.ID {
	case "motion.down", "motion.scroll.down", "motion.up", "motion.scroll.up",
		"motion.half.down", "motion.half.up", "motion.page.down", "motion.page.up",
		"motion.top":
	case "motion.bottom":
		if !hasInfo {
			return core.Next(s)
		}
	default:
		return core.Next(s)
	}
	next, _, _ := traits.ScrollStep(scrollStateFromInfo(a.pageScrollOffset(pageID), info, hasInfo), a.scrollConfig(), c)
	a.setPageScrollOffset(pageID, next.OffsetY)
	return core.Next(s)
}

// registerPageTargets registers the reading page (ModePage) on its scroll
// region and every node drawn in it: the canvas moves the row of a table or
// tree, the link of a markdown block, or scrolls the page (pageScrollMotion).
// Outside page mode it leaves motions to the app's focus steps.
func (a *App) registerPageTargets(_ core.State, root ui.ViewNode, reg *traits.TargetRegistry) {
	page := root.Find(views.PageScrollID)
	if page == nil {
		return
	}
	target := a.stateTarget(func(s core.State, c core.Command) (core.StepResult, bool) {
		if a.Engine.Mode(s) != ModePage {
			return core.StepResult{}, false
		}
		return a.pageScrollMotion(s, c), true
	})
	walkNodes(page, func(n *ui.ViewNode) {
		if n.ID != "" {
			reg.Register(n.ID, target)
		}
	})
}

func (a *App) pageLeave(s core.State, _ core.Command) core.StepResult {
	if a.Engine.Mode(s) != ModePage {
		return core.Next(s)
	}
	if next, handled := a.leaveProjectPage(s); handled {
		return core.Next(next)
	}
	pageID := a.activeSitePageIDFor(s)
	target := tocPrefix + pageID
	nodes := a.focusables(s)
	if !slices.ContainsFunc(nodes, func(n ui.FocusNode) bool { return n.ID == target }) {
		target = railTable
		if isProjectTab(s.ActivePage) {
			target = projectPanesTree
		}
		for _, n := range nodes {
			if strings.HasPrefix(n.ID, tocPrefix) {
				target = n.ID
				break
			}
		}
		if isProjectTab(s.ActivePage) && target == projectPanesTree && slices.ContainsFunc(nodes, func(n ui.FocusNode) bool { return n.ID == siteScreen }) {
			target = siteScreen
		}
	}
	a.say("left page")
	return core.Next(withMode(withFocus(s, target), ModeNormal))
}

func (a *App) pageInteractiveNodes(s core.State) []string {
	root := a.View(s)
	content := root.Find("site.content")
	if content == nil {
		return nil
	}
	var ids []string
	var walk func(n *ui.ViewNode)
	walk = func(n *ui.ViewNode) {
		if n.ID != "" && n.ID != views.PageScrollID && n.Focusable {
			ids = append(ids, n.ID)
			if n.Kind == ui.KindCard {
				return
			}
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
	}
	walk(content)
	return ids
}

func (a *App) pageStepItem(delta int) func(core.State, core.Command) core.StepResult {
	return func(s core.State, _ core.Command) core.StepResult {
		items := a.pageInteractiveNodes(s)
		if len(items) == 0 {
			return core.Next(withFocus(s, views.PageScrollID))
		}
		cur := slices.Index(items, s.ActiveFrame().FocusID)
		var nextID string
		if cur < 0 {
			if delta >= 0 {
				nextID = items[0]
			} else {
				nextID = items[len(items)-1]
			}
		} else {
			idx := ((cur+delta)%len(items) + len(items)) % len(items)
			nextID = items[idx]
		}
		if !a.scrollPageReveal(s, a.activeSitePageIDFor(s), nextID) {
			return core.Next(s)
		}
		return core.Next(withFocus(s, nextID))
	}
}

func (a *App) foldTOCGroup(s core.State, group, action string) core.StepResult {
	if group == "" {
		return core.Next(s)
	}
	if a.panes.tocCollapsed == nil {
		a.panes.tocCollapsed = map[string]bool{}
	}
	expanded := resolveFoldNext(!a.panes.tocCollapsed[group], action)
	a.panes.tocCollapsed[group] = !expanded
	if a.panes.tocCollapsed[group] {
		a.say("collapsed %s group", group)
	} else {
		a.say("expanded %s group", group)
	}
	return core.Next(s)
}

func (a *App) tocGroupToggle(s core.State, _ core.Command) core.StepResult {
	focus := s.ActiveFrame().FocusID
	group, ok := strings.CutPrefix(focus, views.TOCGroupPrefix)
	if !ok || group == "" {
		return core.Next(s)
	}
	return a.foldTOCGroup(s, group, "toggle")
}
