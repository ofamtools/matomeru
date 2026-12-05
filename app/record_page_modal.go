package app

import (
	"cmp"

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
	// ModeRecordPage is the record page modal's mode. It inherits only the
	// global mode: the keys of the record page are its own rows
	// (bindings/record_page.json), so no key of the page behind it applies.
	ModeRecordPage = "record-page"
	// Record edit surfaces (setting edit.surface, record.edit's surface).
	EditSurfacePage = "page"
	EditSurfaceForm = "form"
)

// recordPagePrefix prefixes the page's node IDs in the modal's view
// (modal.ContentModal.NodeID), so they never meet the IDs of the Show tab or
// the index pane drawn under the modal.
const recordPagePrefix = "modal." + recordPageModalID + "/"

const (
	recordPageWidthPct  = 84
	recordPageHeightPct = 88
)

// recordPage is ref's record page as the modal draws it: what the index
// pane draws (showPageWith, setting index.paneLayout), fitted to the modal.
func (a *App) recordPage(ref core.Ref, focus string, w int) ui.ViewNode {
	return a.recordPageAt(ref, focus, w, recordPageWidthPct)
}

// recordPageAt is recordPage fitted to a modal pct percent of w wide.
func (a *App) recordPageAt(ref core.Ref, focus string, w, pct int) ui.ViewNode {
	if w <= 0 && a.Shell != nil {
		w = a.Shell.W
	}
	opts := a.showOptionsFor(ref)
	opts.RelatedScrollOffset, opts.PropsScrollOffset = nil, nil
	if w > 0 {
		opts.Width = max(20, w*pct/100-4)
	}
	opts.Layout = a.hostShowLayout("", SetIndexPaneLayout, opts.Layout)
	opts = a.hostRelationOptions(a.hostShowOptions(opts), ref)
	return a.showPageWith(ref, focus, opts)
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
	field, _ = n.Facts["field"].(string)
	row, _ = n.Facts["subField"].(string)
	if row == "" {
		row = field
	}
	return field, row
}

// openRecordPage opens ref's record page in the one content modal
// (modal.NewContent), focused on field's row when the page draws one
// (record.edit on the page surface). Opening it again re-targets the open
// modal. The container owns the overlay, the ID prefix, the focus trap, the
// focus moves and close; every other verb runs on the focused row through
// the app's handlers, as on the Show tab.
func (a *App) openRecordPage(s core.State, target core.Ref, field string) core.State {
	return a.openRecordPageWith(s, target, field, recordPageLayout{})
}

// recordPageLayout is how a record page modal is placed and framed: the
// record page's own centred size when zero (record.edit), or the
// inspector's placement, anchor, size and subject strip (record.inspect).
type recordPageLayout struct {
	Placement, AnchorID string
	WidthPct, HeightPct int
	Wrap                func(page ui.ViewNode) ui.ViewNode // the subject strip around the page
	inspector           bool
}

// openRecordPageWith is openRecordPage placed and framed by lay.
func (a *App) openRecordPageWith(s core.State, target core.Ref, field string, lay recordPageLayout) core.State {
	ref := &target // the modal follows the record when its ID or kind changes (followRecord)
	a.nav.recordPageRef = ref
	a.insp.open = lay.inspector
	widthPct, heightPct := cmp.Or(lay.WidthPct, recordPageWidthPct), cmp.Or(lay.HeightPct, recordPageHeightPct)
	focus := showHeader
	if field != "" {
		page := a.recordPage(*ref, showHeader, 0)
		for _, id := range []string{"show.prop." + field, "show.field." + field} {
			if n := page.Find(id); n != nil && n.Focusable {
				focus = id
				break
			}
		}
	}
	a.say("%s", a.title(*ref))
	return a.pushModal(s, modal.NewContent(modal.ContentSpec{
		ID:    recordPageModalID,
		Scope: ScopeRecordPage,
		ModeFunc: func() string {
			if a.fieldEditing(*ref) {
				return ModeFieldEdit // the page's inline editor has the keys
			}
			return ModeRecordPage
		},
		TitleFunc: func(ov ui.ViewNode) string {
			if header := ov.Find(recordPagePrefix + showHeader); header != nil && header.Title != "" {
				return header.Title
			}
			return ref.Kind + " " + ref.ID
		},
		WidthPct:     widthPct,
		HeightPct:    heightPct,
		Placement:    lay.Placement,
		AnchorID:     lay.AnchorID,
		Ref:          ref,
		InitialFocus: focus,
		Render: func(w, _ int, focusID string) []ui.ViewNode {
			page := a.recordPageAt(*ref, focusID, w, widthPct)
			if lay.Wrap != nil {
				page = lay.Wrap(page)
			}
			return []ui.ViewNode{page}
		},
		OnCommand: func(cmd core.Command, focusID string) modal.Result {
			if delta, ok := showRegionDelta[cmd.ID]; ok {
				return a.recordPageRegionJump(*ref, focusID, delta)
			}
			if cmd.ID == CmdShowFoldToggle {
				return a.recordPageRelationFold(*ref, cmd, focusID)
			}
			return a.recordPageCellMove(*ref, cmd, focusID)
		},
	}))
}

// recordPageRegionJump moves the record page modal's focus to the next or
// previous Show region (show.region.next / .prev, } and {).
func (a *App) recordPageRegionJump(ref core.Ref, focusID string, delta int) modal.Result {
	target := nextShowRegion(a.recordPage(ref, focusID, 0), focusID, delta)
	if target == "" {
		return modal.Result{Handled: true}
	}
	return modal.Result{Handled: true, FocusID: target}
}

// recordPageCellMove moves the record page modal's focus between cells
// (cellStep), as on the Show tab and the index pane; a motion that is not a
// cell move is left to the modal's own focus moves.
func (a *App) recordPageCellMove(ref core.Ref, cmd core.Command, focusID string) modal.Result {
	if !a.cellFocusEnabled() {
		return modal.Result{}
	}
	page := a.recordPage(ref, focusID, 0)
	target, ok := cellStep(page, ui.Focusables(page, nil), focusID, cmd.ID, cmd.Times(), &a.nav.cellCol)
	if !ok {
		return modal.Result{}
	}
	return modal.Result{Handled: true, FocusID: target}
}
