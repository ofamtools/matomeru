package app

import (
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// Pages stay open (pages.keepOpen, on by default). The page list (the top
// tab strip) changes only by explicit verbs: opening a page adds it or
// focuses it, and only view.tab.close (and project.tab.close) takes one
// away. A page the strip lists only while it is active (a standalone page, a
// template page such as a noun index, a page whose tab setting is off) is
// remembered here the first time it is shown and stays listed after the user
// moves on. A page the strip already listed is remembered too, so that when
// its definition goes away (its page record archived or deleted) it stays
// and says so; while it exists its own tab setting decides whether it is
// listed.
//
// With pages.keepOpen off nothing is remembered and the strip lists only the
// fixed pages, the open Show and project tabs and the active page.

// openPage is one page the user opened: its ID, the title it had then
// (shown when its definition is gone), and whether the strip listed it
// already (a fixed page: its own tab setting decides whether it is listed,
// and only its definition going away keeps it here).
type openPage struct {
	id, title string
	listed    bool
}

// openPageList is the remembered pages in the order they were opened, and
// the last page ID found not to be one (so settle looks it up once).
type openPageList struct {
	pages   []openPage
	skipped string
}

func (a *App) keepPagesOpen() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetPagesKeepOpen, true)
}

// pageTitleOf is the title of the page id names through the page catalog
// (configured spaces and template pages) or the standalone pages.
func (a *App) pageTitleOf(id string) (string, bool) {
	if page, ok := standalonePages[id]; ok && page.render != nil {
		return page.title, true
	}
	for _, sp := range a.spaceDefs() {
		if sp.id == id {
			return sp.title, true
		}
	}
	if tb, ok := a.templatePageTab(id); ok {
		return tb.title, true
	}
	return "", false
}

func (a *App) openPageIndex(id string) int {
	if a == nil || a.nav == nil {
		return -1
	}
	return slices.IndexFunc(a.nav.openPages.pages, func(p openPage) bool { return p.id == id })
}

// isKeptPage reports whether id is a page the user opened and has not closed.
func (a *App) isKeptPage(id string) bool {
	return id != "" && a.keepPagesOpen() && a.openPageIndex(id) >= 0
}

// keepPageOpen remembers the page id when it is one the page catalog or the
// standalone pages name (Show, promoted and project tabs have lists of their
// own).
func (a *App) keepPageOpen(id string) {
	if id == "" || a.nav == nil || !a.keepPagesOpen() || a.nav.openPages.skipped == id || a.openPageIndex(id) >= 0 {
		return
	}
	title, ok := a.pageTitleOf(id)
	if !ok {
		a.nav.openPages.skipped = id
		return
	}
	a.nav.openPages.pages = append(a.nav.openPages.pages, openPage{id: id, title: title, listed: a.isValidTopTab(id)})
}

// openPagesKey is the remembered pages for the top tabs' cache key.
func (a *App) openPagesKey() string {
	if a == nil || a.nav == nil || !a.keepPagesOpen() {
		return ""
	}
	ids := make([]string, len(a.nav.openPages.pages))
	for i, p := range a.nav.openPages.pages {
		ids[i] = p.id
	}
	return strings.Join(ids, ",")
}

// buildKeptPageTabs are the tabs of the remembered pages the strip does not
// list already.
func (a *App) buildKeptPageTabs(listed []topTabDef) []topTabDef {
	if a == nil || a.nav == nil || !a.keepPagesOpen() {
		return nil
	}
	var out []topTabDef
	for _, p := range a.nav.openPages.pages {
		if slices.ContainsFunc(listed, func(tb topTabDef) bool { return tb.id == p.id }) {
			continue
		}
		title, ok := a.pageTitleOf(p.id)
		if ok && p.listed {
			continue // a fixed page its tab setting left out of the strip
		}
		if !ok {
			title = p.title
		}
		out = append(out, topTabDef{id: p.id, title: title, kept: true, gone: !ok})
	}
	return out
}

// listedPageSpace draws a tab that a list of open pages holds: a Show or
// promoted tab, or a remembered page (the page itself, closable, or a plain
// notice when its definition is gone; a project tab whose project is gone
// draws the project tab's own notice).
func (a *App) listedPageSpace(s core.State, tb topTabDef) (ui.ViewNode, bool) {
	switch {
	case tb.viewTab:
		return a.viewTabSpace(s, tb.id), true
	case tb.gone && tb.dynamic:
		return a.projectTabSpace(s, tb.projectID), true
	case tb.gone:
		return ui.ViewNode{
			ID:     "page.gone",
			Kind:   ui.KindPanel,
			Scope:  ScopeViewTab,
			Title:  tb.title,
			Border: true,
			Facts:  map[string]any{"closableTab": true, "canCloseTab": true, "empty": true},
			Children: []ui.ViewNode{
				text("page.gone.msg", "This page is not defined any more: its definition was archived, deleted or renamed. It stays in the page list until you close it.", "warning"),
			},
		}, true
	case tb.kept:
		tb.kept = false
		node := a.spaceForTab(s, tb)
		node.Facts = mergeFacts(map[string]any{"closableTab": true, "canCloseTab": true}, node.Facts)
		return node, true
	}
	return ui.ViewNode{}, false
}

// closeKeptPage removes the remembered page id and, when it is the active
// page, shows the tab before it. ok is false when id is not remembered.
func (a *App) closeKeptPage(s core.State, id string) (core.State, bool) {
	idx := a.openPageIndex(id)
	if idx < 0 || !a.keepPagesOpen() {
		return s, false
	}
	tabs := a.topTabs()
	at := slices.IndexFunc(tabs, func(tb topTabDef) bool { return tb.id == id })
	a.nav.openPages.pages = slices.Delete(a.nav.openPages.pages, idx, idx+1)
	if at >= 0 && !tabs[at].kept {
		a.say("%s is one of the listed pages; its tab setting takes it out of the list", tabs[at].title)
		return s, true
	}
	a.pruneViewTabJumps(id)
	if active := s.ActivePage; active == id {
		target := a.defaultStartSpace()
		if at > 0 {
			target = tabs[at-1].id
		}
		s = a.openSpace(s, target)
	}
	a.say("closed page")
	return s, true
}
