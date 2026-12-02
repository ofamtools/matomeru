package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// factFocusRegion marks a node whose focusable descendants form one focus
// region (a column h and l move between), declared in page data.
const factFocusRegion = "focusRegion"

func (a *App) selectionShowEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetPageSelectionShow, true)
}

// bindSelection fills a selectionOf panel with rec, its table's focused
// record: the record's full Show page (props, then its relations) when the
// panel declares selectionView show and pages.selectionShow is on, else the
// short summary, fitted to width (the panel's inner width last frame, 0 when
// not drawn yet). The Show page's node IDs are prefixed with the panel's ID,
// so they are unique per page instance and never meet a Show tab's.
func (a *App) bindSelection(node *ui.ViewNode, props mtmconfig.PagePanelProps, rec data.Record, focusID string, width int) {
	schema := a.schema(rec.Kind)
	if props.SelectionView != mtmconfig.SelectionViewShow || !a.selectionShowEnabled() {
		detail := a.detail(node.ID, schema, rec)
		node.Title, node.Children = detail.Title, detail.Children
		node.Badges = append(slices.Clone(node.Badges), detail.Badges...)
		return
	}
	prefix := node.ID + "/"
	inner, _ := strings.CutPrefix(focusID, prefix)
	opts := a.showOptionsFor(rec.Ref())
	// Explicit scroll offsets belong to the Show tab that set them.
	opts.RelatedScrollOffset, opts.PropsScrollOffset = nil, nil
	if width > 0 {
		opts.Width = width // the layout fits the panel, not the screen
	}
	page := a.showPageWith(rec.Ref(), inner, opts)
	prefixNodeIDs(&page, prefix)
	node.Title = views.Title(schema, rec)
	node.Children = []ui.ViewNode{page}
}

// prefixNodeIDs prefixes every ID in n's subtree.
func prefixNodeIDs(n *ui.ViewNode, prefix string) {
	if n.ID != "" {
		n.ID = prefix + n.ID
	}
	n.Children = slices.Clone(n.Children)
	for i := range n.Children {
		prefixNodeIDs(&n.Children[i], prefix)
	}
}

// shownInFocus is the record of the Show page that holds the focus, read
// from the focus's context chain (the record frame inside the Show scope),
// wherever that Show page is drawn.
func (a *App) shownInFocus(s core.State) (core.Ref, bool) {
	chain := ui.ContextChain(a.View(s), s.ActiveFrame().FocusID, nil)
	for i, f := range chain {
		if f.Scope != views.ScopeShow {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if sub := chain[j].Subject; sub != nil && sub.ID != "" {
				return *sub, true
			}
		}
	}
	return core.Ref{}, false
}
