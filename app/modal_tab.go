package app

import (
	"fmt"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/modal"
)

// Promoting a modal to a page tab (modal.tab, modal.CmdTab). The stack
// answers modal.tab for any modal with Result.Detach; the app takes the
// modal off the stack without closing it and hosts that same modal object
// in a closable view tab (viewTab.body), drawn through modal.Docked. The
// tab's frame runs in the modal's own mode and focus, and the modal keeps
// handling every command it handled as an overlay (motions, filter,
// actions), so the page is the modal, not a copy of it. view.tab.close
// closes the tab; the modal's own close (esc, q, a pick that closes it) goes
// back to the page it came from and leaves the tab listed (pages.keepOpen;
// off: it closes the tab).

// modalTabPrefix starts a promoted modal's tab ID (a view tab ID).
const modalTabPrefix = ViewTabPrefix + "modal."

// modalToTab moves the top modal into a new view tab and shows it.
func (a *App) modalToTab(s core.State) core.State {
	if a.modals == nil || a.modals.Top() == nil {
		a.say("no modal to move into a tab")
		return s
	}
	originPage := s.ActivePage
	origin := s.Pages[originPage]
	s, m := a.modals.Detach(s)
	vt := &viewTab{
		id:          a.allocModalTabID(m.ID()),
		body:        m,
		returnPage:  originPage,
		returnFocus: origin.FocusID,
		returnMode:  origin.Mode,
	}
	a.nav.viewTabs = append(a.nav.viewTabs, vt)
	s.ActivePage = vt.id
	a.say("%s · moved into a tab", strings.TrimPrefix(a.modalTabTitle(vt), "• "))
	return withPage(s, vt.id, m.FocusID(), m.Mode())
}

func (a *App) allocModalTabID(modalID string) string {
	base := modalTabPrefix + modalID
	if a.viewTabByID(base) == nil {
		return base
	}
	for i := 2; ; i++ {
		if cand := fmt.Sprintf("%s.%d", base, i); a.viewTabByID(cand) == nil {
			return cand
		}
	}
}

// modalTabTitle is the tab strip title of a promoted modal: its overlay
// title.
func (a *App) modalTabTitle(vt *viewTab) string {
	w, h := 0, 0
	if a.Shell != nil {
		w, h = a.Shell.W, a.Shell.H
	}
	title := strings.TrimSpace(vt.body.View(w, h).Title)
	if title == "" {
		title = vt.body.ID()
	}
	return "• " + clip(title, 26)
}

// pageModal is the modal the active page hosts (a promoted modal's tab),
// or nil.
func (a *App) pageModal(s core.State) modal.Modal {
	if vt := a.viewTabByID(s.ActivePage); vt != nil {
		return vt.body
	}
	return nil
}

// pageModalHandled offers c to the active page's promoted modal. Its result
// applies as an overlay's would, except that closing the modal closes its
// tab and its mode and focus become the page frame's.
func (a *App) pageModalHandled(s core.State, m modal.Modal, c core.Command) (core.StepResult, bool) {
	res := m.Handle(c)
	if !res.Handled {
		return core.StepResult{}, false
	}
	tab := s.ActivePage
	if res.Close {
		res.Close = false
		m.OnClose(res.CloseReason)
		if vt := a.viewTabByID(tab); vt != nil && a.keepPagesOpen() {
			// The modal's own close (esc, a pick) goes back; the page stays.
			s = a.leaveViewTab(s, vt)
		} else {
			s = a.closeViewTabByID(s, tab)
		}
	} else {
		mode, focus := res.Mode, res.FocusID
		if mode == "" {
			mode = m.Mode()
		}
		if focus == "" {
			focus = m.FocusID()
		}
		s = withPage(s, tab, focus, mode)
	}
	res.Mode, res.FocusID = "", ""
	return a.applyModalResult(s, res), true
}
