package app

import (
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
)

// The record page modal: record.edit opens the record's page (the Show page
// the index right pane draws) over the current page. It is the same code as
// the pane: showPageWith, with node IDs prefixed per host.
const (
	recordPageModalID = "record.page"
	// ScopeRecordPage is the record page modal's overlay scope; the page
	// inside keeps its own scopes (show, the record's kind).
	ScopeRecordPage = "record.page"
	// ModeRecordPage is the record page modal's mode; it falls back to
	// normal, so every key of the Show page works inside it.
	ModeRecordPage = "record-page"
	// Record edit surfaces (setting edit.surface, record.edit's surface).
	EditSurfacePage = "page"
	EditSurfaceForm = "form"
)

// recordPageModal hosts one record's page. focus is the focused node's ID
// inside the page (without the host prefix).
type recordPageModal struct {
	a     *App
	ref   core.Ref
	focus string
}

var _ modal.Modal = (*recordPageModal)(nil)

// recordPagePrefix prefixes the page's node IDs, so they never meet the
// IDs of the Show tab or the index pane drawn under the modal.
const recordPagePrefix = "modal." + recordPageModalID + "/"

func (m *recordPageModal) ID() string    { return recordPageModalID }
func (m *recordPageModal) Scope() string { return ScopeRecordPage }
func (m *recordPageModal) Mode() string {
	if m.a.fieldEditing(m.ref) {
		return ModeFieldEdit // the page's inline editor has the keys
	}
	return ModeRecordPage
}
func (m *recordPageModal) FocusID() string { return recordPagePrefix + m.focus }

// page is the record page as the modal draws it, IDs prefixed.
func (m *recordPageModal) page(w int) ui.ViewNode {
	opts := m.a.showOptionsFor(m.ref)
	opts.RelatedScrollOffset, opts.PropsScrollOffset = nil, nil
	if w > 0 {
		opts.Width = max(20, w*recordPageWidthPct/100-4)
	}
	// The modal draws what the index pane draws (setting index.paneLayout).
	opts.Layout = m.a.hostShowLayout("", SetIndexPaneLayout, opts.Layout)
	page := m.a.showPageWith(m.ref, m.focus, opts)
	prefixNodeIDs(&page, recordPagePrefix)
	return page
}

const (
	recordPageWidthPct  = 84
	recordPageHeightPct = 88
)

func (m *recordPageModal) View(w, _ int) ui.ViewNode {
	page := m.page(w)
	m.keepFocus(page)
	title := m.ref.Kind + " " + m.ref.ID
	if header := page.Find(recordPagePrefix + showHeader); header != nil && header.Title != "" {
		title = header.Title
	}
	ov := modal.Overlay(modal.OverlaySpec{
		ID:        recordPageModalID,
		Scope:     ScopeRecordPage,
		Title:     title,
		WidthPct:  recordPageWidthPct,
		HeightPct: recordPageHeightPct,
		Ref:       &m.ref,
		Children:  []ui.ViewNode{page},
	})
	// The page's rows carry their own facts in their own frames, as in the
	// pane; mirrored onto the overlay, one row's facts (column, subField)
	// would reach every other row's key guards.
	ov.Facts = nil
	return ov
}

// keepFocus keeps the focus on a row the page still draws (a save or a
// toggle of the show-empty mode can remove the focused row): the header
// otherwise. It reports whether the focus moved.
func (m *recordPageModal) keepFocus(page ui.ViewNode) bool {
	nodes := recordPageFocusables(page)
	if slices.Contains(nodes, recordPagePrefix+m.focus) || len(nodes) == 0 {
		return false
	}
	m.focus = strings.TrimPrefix(nodes[0], recordPagePrefix)
	return true
}

// SettleFocus is keepFocus after a command changed what the page draws
// (App.settle calls it on the top modal, then syncs the modal's frame).
func (m *recordPageModal) SettleFocus() bool {
	w := 0
	if m.a.Shell != nil {
		w = m.a.Shell.W
	}
	return m.keepFocus(m.page(w))
}

// recordPageFocusables lists the page's focusable node IDs in drawing order.
func recordPageFocusables(page ui.ViewNode) []string {
	var nodes []fnode
	collectFocus(&page, "", &nodes)
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.id
	}
	return out
}

func (m *recordPageModal) OnClose(modal.CloseReason) {}

// Handle moves the focus over the page's rows (motions are visual: drawing
// order) and closes on modal.cancel; every other verb runs on the focused
// row through the app's handlers, as on the Show tab.
func (m *recordPageModal) Handle(cmd core.Command) modal.Result {
	switch cmd.ID {
	case modal.CmdCancel:
		return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseCancel}
	}
	delta, ok := recordPageMotion(cmd)
	if !ok {
		return modal.Result{}
	}
	w := 0
	if m.a.Shell != nil {
		w = m.a.Shell.W
	}
	nodes := recordPageFocusables(m.page(w))
	if len(nodes) == 0 {
		return modal.Result{Handled: true}
	}
	cur := slices.Index(nodes, recordPagePrefix+m.focus)
	to := min(max(cur+delta, 0), len(nodes)-1)
	if cur < 0 {
		to = 0
	}
	m.focus = strings.TrimPrefix(nodes[to], recordPagePrefix)
	return modal.Result{Handled: true}
}

// recordPageMotion is how many rows a motion moves the record page's focus.
func recordPageMotion(cmd core.Command) (int, bool) {
	n := cmd.Times()
	switch cmd.ID {
	case "motion.down":
		return n, true
	case "motion.up":
		return -n, true
	case "motion.half.down", "motion.block.next", "motion.group.next":
		return 5 * n, true
	case "motion.half.up", "motion.block.prev", "motion.group.prev":
		return -5 * n, true
	case "motion.page.down":
		return 10 * n, true
	case "motion.page.up":
		return -10 * n, true
	case "motion.top":
		return -1 << 20, true
	case "motion.bottom":
		return 1 << 20, true
	}
	return 0, false
}

// editSurface is the surface record.edit opens: its surface argument, else
// the edit.surface setting.
func (a *App) editSurface(c core.Command) string {
	if s := c.Arg("surface"); s == EditSurfacePage || s == EditSurfaceForm {
		return s
	}
	if a.cfg != nil && a.cfg.Settings != nil && a.cfg.Settings.String(SetEditSurface, EditSurfacePage) == EditSurfaceForm {
		return EditSurfaceForm
	}
	return EditSurfacePage
}

// focusedField is the focused record page row's field (facts.field) and
// the row's own name (facts.subField for a part of an object field, else
// the field); "" when the focus is not on a field row.
func (a *App) focusedField(s core.State) (field, row string) {
	root := a.View(s)
	n := root.Find(s.ActiveFrame().FocusID)
	if n == nil {
		return "", ""
	}
	if col, _ := n.Facts["column"].(bool); col {
		return "", ""
	}
	field, _ = n.Facts["field"].(string)
	row, _ = n.Facts["subField"].(string)
	if row == "" {
		row = field
	}
	return field, row
}

// openRecordPage opens ref's record page in the modal, focused on field's
// row when the page draws one (record.edit on the page surface). Opening it
// again re-targets the open modal.
func (a *App) openRecordPage(s core.State, ref core.Ref, field string) core.State {
	m := &recordPageModal{a: a, ref: ref, focus: showHeader}
	if field != "" {
		w := 0
		if a.Shell != nil {
			w = a.Shell.W
		}
		nodes := recordPageFocusables(m.page(w))
		for _, id := range []string{"show.prop." + field, "show.field." + field} {
			if slices.Contains(nodes, recordPagePrefix+id) {
				m.focus = id
				break
			}
		}
	}
	a.say("%s", a.title(ref))
	return a.pushModal(s, m)
}
