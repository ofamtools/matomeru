package app

import (
	"reflect"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
)

// Viewports: every list, tree, picker, reader and form the app holds takes
// its scroll margin (viewportConfigFor) and, once laid out, the rows it is
// drawn in through traits.ViewportConfigurable. configureViewports walks the
// filter registry and the modal stack; it checks for the interface only,
// never for an ID or a widget type.

// viewportApplied is the margin and height last given to one viewport.
type viewportApplied struct{ scrollOff, height int }

// ownedByModal reports whether id names an open modal, the node it focuses
// or the filterable it registers, so its viewport takes the popup margin.
func (a *App) ownedByModal(id string) bool {
	if a == nil || a.modals == nil || id == "" {
		return false
	}
	for _, mid := range a.modals.IDs() {
		m := a.modals.Get(mid)
		if mid == id || m.FocusID() == id {
			return true
		}
		if fm, ok := m.(filterableModal); ok {
			if fid, _ := fm.Filterable(); fid == id {
				return true
			}
		}
	}
	return false
}

// configureViewports gives every viewport its margin and its drawn height:
// each widget in the filter registry (height of the node with its ID) and
// each open modal (height of the node it focuses). A widget reached twice
// in one walk is configured once, and one whose values have not changed
// since the last walk is left alone. Called before each view build
// (heights from the previous frame's layout) and when the settings change.
func (a *App) configureViewports() {
	if a == nil || a.nav == nil {
		return
	}
	next := make(map[any]viewportApplied, len(a.nav.viewports))
	apply := func(id, nodeID string, vc traits.ViewportConfigurable) {
		want := viewportApplied{a.viewportConfigFor(id), a.viewportHeight(nodeID)}
		var key any
		if reflect.TypeOf(vc).Comparable() {
			key = vc
			if _, seen := next[key]; seen {
				return
			}
			next[key] = want
			if prev, ok := a.nav.viewports[key]; ok && prev == want {
				return
			}
		}
		vc.SetScrollOff(want.scrollOff)
		if want.height > 0 {
			vc.SetViewportHeight(want.height)
		}
	}
	a.filterRegistry().Each(func(id string, f traits.Filterable) {
		if vc, ok := f.(traits.ViewportConfigurable); ok {
			apply(id, id, vc)
		}
	})
	if a.modals != nil {
		for _, id := range a.modals.IDs() {
			m := a.modals.Get(id)
			if vc, ok := m.(traits.ViewportConfigurable); ok {
				apply(id, m.FocusID(), vc)
			}
		}
	}
	a.nav.viewports = next
}

// viewportHeight is the number of rows node id is drawn in: its content rect
// (inside any border) in the last frame's layout, else its rect, else 0.
func (a *App) viewportHeight(id string) int {
	if a.Shell == nil || id == "" {
		return 0
	}
	l := a.Shell.State.Layout
	if r, ok := l.InnerRects[id]; ok {
		return r.H
	}
	return l.Rects[id].H
}

// Viewport forwarding of the app's adapters, so configureViewports reaches
// the widgets they wrap.

// SetScrollOff forwards the margin to the registered table.
func (f tableFieldFilterable) SetScrollOff(n int) {
	if tbl := f.current(); tbl != nil {
		tbl.SetScrollOff(n)
	}
}

// SetViewportHeight forwards the table node's drawn height to the table.
func (f tableFieldFilterable) SetViewportHeight(h int) {
	if tbl := f.current(); tbl != nil {
		tbl.SetViewportHeight(h)
	}
}

// HandleMotion forwards a motion to the registered table (traits.Navigable).
func (f tableFieldFilterable) HandleMotion(c core.Command) bool {
	tbl := f.current()
	return tbl != nil && tbl.HandleMotion(c)
}

// HandleMotion forwards a motion to the table once it is built.
func (f lazyTableFilterable) HandleMotion(c core.Command) bool {
	tbl := f.existing()
	return tbl != nil && tbl.HandleMotion(c)
}

// SetScrollOff forwards the margin to the table once it is built.
func (f lazyTableFilterable) SetScrollOff(n int) {
	if tbl := f.existing(); tbl != nil {
		tbl.SetScrollOff(n)
	}
}

// SetViewportHeight forwards the drawn height to the table once it is built.
func (f lazyTableFilterable) SetViewportHeight(h int) {
	if tbl := f.existing(); tbl != nil {
		tbl.SetViewportHeight(h)
	}
}

// SetScrollOff forwards the margin to the binding editor.
func (m *bindingsModal) SetScrollOff(n int) {
	if ed := m.a.bind.bindEd; ed != nil {
		ed.SetScrollOff(n)
	}
}

// SetViewportHeight takes h, the rows of the node the modal focuses. Outside
// filter mode that is the declarations table, and the editor's height is h
// plus its filter row and, while one shows, its error line.
func (m *bindingsModal) SetViewportHeight(h int) {
	ed := m.a.bind.bindEd
	if ed == nil || m.FocusID() != bindingsTable {
		return
	}
	if ed.FilterError() != "" {
		h++
	}
	ed.SetViewportHeight(h + 1)
}
