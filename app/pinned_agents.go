package app

import (
	"fmt"
	"slices"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/table"
)

// Commands for B2: Pin / Bookmark Agents (anywhere jump, cycle, send prompt).
const (
	CmdPanePin             = "pane.pin"
	CmdPaneUnpin           = "pane.unpin"
	CmdPaneTogglePin       = "pane.togglePin"
	CmdPaneJumpPinned      = "pane.jumpPinned"
	CmdPaneCyclePinnedNext = "pane.cyclePinnedNext"
	CmdPaneCyclePinnedPrev = "pane.cyclePinnedPrev"
	CmdPaneSendToPinned    = "pane.sendToPinned"
)

func (a *App) pinnedAgentChromeEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetPinnedAgentChrome, true)
}

func (a *App) registerPinnedAgents() {
	a.handle(CmdPanePin, a.panePin)
	a.handle(CmdPaneUnpin, a.paneUnpin)
	a.handle(CmdPaneTogglePin, a.paneTogglePin)
	a.handle(CmdPaneCyclePinnedNext, a.paneCyclePinned(1))
	a.handle(CmdPaneCyclePinnedPrev, a.paneCyclePinned(-1))
	a.handle(CmdPaneSendToPinned, a.paneSendToPinned)
}

// --- Pin state queries & resolution --------------------------------------------

func (a *App) pinnedPanes() []data.Record {
	if a == nil || a.Store == nil {
		return nil
	}
	// The chrome asks on every frame: read the panes again only when the
	// store moved.
	rev := a.storeRev()
	if a.panes != nil && a.panes.pinnedPanesCache != nil && a.panes.pinnedPanesRev == rev {
		return a.panes.pinnedPanesCache
	}
	res, err := a.Store.Query(data.Query{Kind: data.KindPane, IncludeArchived: false})
	if err != nil {
		return nil
	}
	pinned := data.SortPinnedPanes(res.Items)
	if a.panes != nil {
		if pinned == nil {
			pinned = []data.Record{}
		}
		a.panes.pinnedPanesCache, a.panes.pinnedPanesRev = pinned, rev
	}
	return pinned
}

func (a *App) activePinnedPane() (*data.Record, int, int) {
	pinned := a.pinnedPanes()
	if len(pinned) == 0 {
		if a.panes != nil {
			a.panes.activePinnedPaneID = ""
		}
		return nil, -1, 0
	}
	idx := 0
	if a.panes != nil && a.panes.activePinnedPaneID != "" {
		if found := slices.IndexFunc(pinned, func(r data.Record) bool { return r.ID == a.panes.activePinnedPaneID }); found >= 0 {
			idx = found
		}
	}
	if a.panes != nil {
		a.panes.activePinnedPaneID = pinned[idx].ID
	}
	cp := pinned[idx]
	return &cp, idx, len(pinned)
}

func (a *App) resolvePinTargetPane(s core.State, c core.Command) (*data.Record, bool) {
	if a.Store == nil {
		return nil, false
	}
	if id := refArgID(c, "pane", data.KindPane); id != "" {
		rec, err := a.Store.Get(core.Ref{Kind: data.KindPane, ID: id})
		return rec, err == nil && rec != nil
	}
	if c.Target != nil && data.IsPaneRef(*c.Target) {
		rec, err := a.Store.Get(*c.Target)
		return rec, err == nil && rec != nil
	}
	if ref, ok := a.subject(s, c); ok && data.IsPaneRef(ref) {
		rec, err := a.Store.Get(ref)
		return rec, err == nil && rec != nil
	}
	if p, ok := a.activePane(s); ok && p != nil {
		return p, true
	}
	return a.termPane(s)
}

func (a *App) setPanePinned(pane data.Record, pinned bool) error {
	fields := map[string]any{"pinned": pinned}
	if pinned {
		fields["pinnedAt"] = a.now().UTC().Format(time.RFC3339)
	} else {
		fields["pinnedAt"] = ""
	}
	_, _, err := a.Store.Patch(data.PatchInput{Ref: pane.Ref(), Fields: fields}, User)
	if err != nil {
		return err
	}
	a.syncActivePinnedAfterChange(pane.ID, pinned)
	a.panes.railCacheKey = ""
	a.viewMemo.gen++
	return nil
}

func (a *App) syncActivePinnedAfterChange(paneID string, pinned bool) {
	if a.panes == nil {
		return
	}
	if pinned {
		a.panes.activePinnedPaneID = paneID
		return
	}
	if a.panes.activePinnedPaneID == paneID {
		a.panes.activePinnedPaneID = ""
		a.activePinnedPane()
	}
}

// --- Handlers ------------------------------------------------------------------

func (a *App) panePin(s core.State, c core.Command) core.StepResult {
	pane, ok := a.resolvePinTargetPane(s, c)
	if !ok {
		a.say("no pane selected to pin")
		return core.Next(s)
	}
	if err := a.setPanePinned(*pane, true); err != nil {
		a.fail("pin pane", err)
		return core.Next(s)
	}
	a.say("★ pinned %s", views.Title(a.schema(data.KindPane), *pane))
	return core.Next(s)
}

func (a *App) paneUnpin(s core.State, c core.Command) core.StepResult {
	pane, ok := a.resolvePinTargetPane(s, c)
	if !ok {
		a.say("no pane selected to unpin")
		return core.Next(s)
	}
	if err := a.setPanePinned(*pane, false); err != nil {
		a.fail("unpin pane", err)
		return core.Next(s)
	}
	a.say("unpinned %s", views.Title(a.schema(data.KindPane), *pane))
	return core.Next(s)
}

func (a *App) paneTogglePin(s core.State, c core.Command) core.StepResult {
	pane, ok := a.resolvePinTargetPane(s, c)
	if !ok {
		a.say("no pane selected to pin")
		return core.Next(s)
	}
	next := !pane.Bool("pinned")
	if err := a.setPanePinned(*pane, next); err != nil {
		a.fail("toggle pin", err)
		return core.Next(s)
	}
	title := views.Title(a.schema(data.KindPane), *pane)
	if next {
		a.say("★ pinned %s", title)
	} else {
		a.say("unpinned %s", title)
	}
	return core.Next(s)
}

func (a *App) paneCyclePinned(delta int) func(core.State, core.Command) core.StepResult {
	return func(s core.State, _ core.Command) core.StepResult {
		pinned := a.pinnedPanes()
		if len(pinned) == 0 {
			a.say("no pinned agents · press p on any pane to pin")
			return core.Next(s)
		}
		curIdx := -1
		if a.panes != nil && a.panes.activePinnedPaneID != "" {
			curIdx = slices.IndexFunc(pinned, func(r data.Record) bool { return r.ID == a.panes.activePinnedPaneID })
		}
		nextIdx := nextPinnedIndex(curIdx, len(pinned), delta)
		target := pinned[nextIdx]
		if a.panes != nil {
			a.panes.activePinnedPaneID = target.ID
		}
		next := a.jumpRoute(a.dropModals(s), target.Ref(), "")
		a.say("★ pinned agent %d/%d: %s", nextIdx+1, len(pinned), views.Title(a.schema(data.KindPane), target))
		return core.Next(next)
	}
}

func nextPinnedIndex(curIdx, total, delta int) int {
	if total <= 1 {
		return 0
	}
	if curIdx < 0 {
		if delta < 0 {
			return total - 1
		}
		return 0
	}
	return (curIdx + delta + total) % total
}

func (a *App) paneSendToPinned(s core.State, _ core.Command) core.StepResult {
	pane, _, _ := a.activePinnedPane()
	if pane == nil {
		a.say("no pinned agent · opening capture modal (alt+a picks an agent)")
		return a.openCaptureCompose(s, core.Command{})
	}
	return a.openCaptureCompose(s, core.Command{Args: map[string]any{"pane": pane.ID}})
}

// --- Chrome & Rail indicators --------------------------------------------------

// pinnedAgentChromeChip returns the subtle top-chrome indicator for the active
// pinned agent, or "" when no agent is pinned or ui.pinnedAgentChrome is off.
func (a *App) pinnedAgentChromeChip() string {
	if !a.pinnedAgentChromeEnabled() {
		return ""
	}
	pane, idx, total := a.activePinnedPane()
	if pane == nil {
		return ""
	}
	title := clip(views.Title(a.schema(data.KindPane), *pane), 22)
	if total > 1 {
		return fmt.Sprintf("★ %s (%d/%d)", title, idx+1, total)
	}
	return "★ " + title
}

// decoratePinnedRailRow adds the pinned facts to a pane rail row. The pin
// itself shows in the row's flag gutter (flag_gutter.go); with the gutter
// off, a ★ marker in front of the title shows it.
func (a *App) decoratePinnedRailRow(row *table.Row, pane data.Record) {
	if row == nil || !pane.Bool("pinned") {
		return
	}
	row.Facts["pinned"] = true
	active, _, _ := a.activePinnedPane()
	isActive := active != nil && active.ID == pane.ID
	row.Facts["activePinned"] = isActive
	if a.styleOptions().FlagGutterOn() {
		return
	}
	if cur, ok := row.Cells["rail"].(string); ok {
		row.Cells["rail"] = "★ " + cur
	}
	row.Badges = append(row.Badges, ui.Badge{Text: "★", Tone: "accent"})
}
