package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	mtmconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

// factFocusRegion marks a node whose focusable descendants form one focus
// region (a column h and l move between), declared in page data.
const factFocusRegion = "focusRegion"

func (a *App) selectionShowEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetPageSelectionShow, true)
}

// paneLock is the record a selectionOf panel stays on while
// index.paneFollowsCursor is off, and whether the focus was inside the panel
// the last time it was drawn.
type paneLock struct {
	ref    core.Ref
	inside bool
}

func (a *App) paneFollowsCursor() bool {
	return a.settingBool(SetIndexPaneFollowsCursor)
}

// bindSelectionOf fills a selectionOf panel with the record selectionRef
// names, read the way a Show page reads it (GetCurrent: a stored record, or
// a served one with its shadow laid over it), so the pane of every noun,
// served or stored, draws its row.
func (a *App) bindSelectionOf(node *ui.ViewNode, props mtmconfig.PagePanelProps, tbl *table.Model, b pageBinding) {
	ref, ok := a.selectionRef(node, tbl, b.focus)
	if !ok {
		return
	}
	if rec, err := a.Store.GetCurrent(ref); err == nil {
		a.bindSelection(node, props, *rec, b.focus, b.inner[node.ID].W)
	}
}

// selectionRef is the record a selectionOf panel draws: the row under its
// table's cursor (index.paneFollowsCursor, the default). With the setting
// off the panel is locked: it keeps the record it drew until the focus moves
// into it, which locks it on the row under the cursor then; a "locked" badge
// says so.
func (a *App) selectionRef(node *ui.ViewNode, tbl *table.Model, focus string) (core.Ref, bool) {
	row, onRow := tbl.FocusedRow()
	onRow = onRow && row.Ref != nil
	if a.paneFollowsCursor() {
		if !onRow {
			return core.Ref{}, false
		}
		return *row.Ref, true
	}
	if a.nav.paneLocks == nil {
		a.nav.paneLocks = map[string]paneLock{}
	}
	lock, locked := a.nav.paneLocks[node.ID]
	inside := strings.HasPrefix(focus, node.ID+"/")
	if onRow && (!locked || (inside && !lock.inside)) {
		lock.ref, locked = *row.Ref, true
	}
	lock.inside = inside
	a.nav.paneLocks[node.ID] = lock
	node.Badges = append(slices.Clone(node.Badges), ui.Badge{Text: "locked", Tone: "muted"})
	return lock.ref, locked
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
	opts.Layout = a.hostShowLayout(props.ShowLayout, props.ShowLayoutSetting, opts.Layout)
	opts = a.hostShowOptions(opts)
	page := a.showPageWith(rec.Ref(), inner, opts)
	ui.PrefixNodeIDs(&page, prefix)
	node.Title = views.Title(schema, rec)
	node.Children = []ui.ViewNode{page}
}

// ShowLayoutFollowShow is the host layout value that keeps the Show tab's
// own layout (setting show.layout).
const ShowLayoutFollowShow = "show"

// hostShowLayout is the Show layout a host (an index pane, the record page
// modal) draws its record in: layout when the host names one, else the value
// of the setting it names; "show", an empty value or no setting keep
// fallback, the Show tab's layout.
func (a *App) hostShowLayout(layout, setting, fallback string) string {
	if layout == "" && setting != "" && a != nil && a.cfg != nil && a.cfg.Settings != nil {
		layout = a.cfg.Settings.String(setting, "")
	}
	if layout == "" || layout == ShowLayoutFollowShow {
		return fallback
	}
	return layout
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
