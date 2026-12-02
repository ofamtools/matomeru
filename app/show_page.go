package app

import (
	"maps"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// showPageWith is the Show page of ref with opts, drawn from one snapshot of
// the store: a Show tab, Work's Show page and a selection panel draw it.
func (a *App) showPageWith(ref core.Ref, focusID string, opts views.ShowOptions) ui.ViewNode {
	snap, err := a.Store.LoadShowSnapshot(ref)
	if err != nil {
		return ui.ViewNode{ID: "show", Kind: ui.KindPanel, Border: true, Title: data.RefText(ref), Children: []ui.ViewNode{
			text("", "This record is not in the store any more ("+err.Error()+"). Backspace goes back.", "warning")}}
	}
	page := views.ShowViewWith(snap, focusID, opts)
	if header := page.Find(showHeader); header != nil {
		// The Show page's record opens with "o" as its row in a list does.
		facts := maps.Clone(header.Facts)
		if facts == nil {
			facts = map[string]any{}
		}
		if a.openable(snap.Record) {
			facts[factOpenable] = true
		}
		a.applyExtensionFacts(snap.Record, facts)
		header.Facts = facts
	}
	a.decorateFieldEdit(&page, ref)
	return page
}
