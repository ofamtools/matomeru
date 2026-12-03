package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// Commands for anywhere-in-portal cycling across Project Portal panes and sections.
const (
	CmdProjectPaneCycle    = "project.pane.cycle"
	CmdProjectSectionCycle = "project.section.cycle"
)

func (a *App) registerProjectCycleHandlers() {
	a.handle(CmdProjectPaneCycle, a.projectPaneCycle)
	a.handle(CmdProjectSectionCycle, a.projectSectionCycle)
}

func cycleWrapIndex(cur, total, dir int) int {
	if total <= 0 {
		return -1
	}
	if dir == 0 {
		dir = 1
	}
	if cur < 0 {
		if dir < 0 {
			return total - 1
		}
		return 0
	}
	return ((cur+dir)%total + total) % total
}

func (a *App) resolveActiveProjectWorkspace(s core.State) (string, projectWorkspaceData, bool) {
	projKey := a.activeProjectWorkspaceKey(s)
	if projKey == "" {
		return "", projectWorkspaceData{}, false
	}
	pc := a.projectCtrl()
	if pc.activeProjectKey != projKey {
		a.View(s)
	}
	groupName := pc.activeGroupName
	projRef := pc.activeProjectRef
	if projRef == nil && a.Store != nil {
		if pid := a.activePortalProjectID(s); pid != "" {
			r := core.Ref{Kind: data.KindTask, ID: pid}
			projRef = &r
			if groupName == "" {
				groupName = a.title(r)
			}
		}
	}
	ws := a.collectProjectWorkspaceData(groupName, projRef)
	return projKey, ws, true
}

func (a *App) currentPortalPaneID(s core.State, projKey string) string {
	if paneID := a.activeChildPaneID(s); paneID != "" {
		return paneID
	}
	cur := s.ActiveFrame().FocusID
	if target, ok := a.projectCtrl().navTarget(projKey, cur); ok && target.Section == "panes" && target.Ref != nil {
		return target.Ref.ID
	}
	if tm := a.projectCtrl().trees[projectPanesTree]; tm != nil && cur == projectPanesTree {
		if row, ok := tm.Focused(); ok && row.Node.Ref != nil {
			return row.Node.Ref.ID
		}
	}
	return ""
}

func (a *App) portalPaneReturnFocus(s core.State, projKey string) string {
	pc := a.projectCtrl()
	if pc.childPaneReturnFocus != nil {
		if saved := strings.TrimSpace(pc.childPaneReturnFocus[projKey]); saved != "" {
			return saved
		}
	}
	cur := s.ActiveFrame().FocusID
	if cur != "" && cur != siteScreen && !strings.HasPrefix(cur, tocPrefix) {
		return cur
	}
	return projectPanesTree
}

// projectPaneCycle walks a project's panes (pane_cycle_list.go): its cycle
// list in the owner's order, else its panes in the order the nav draws them
// (panes.cycle.source), skipping the states panes.cycle.skip names, wrapping
// at the ends (panes.cycle.wrap). The project is the project argument, the
// open Project Portal's, or the current pane's (panes.cycle.anywhere off
// keeps it to the portal). From a live terminal (ctrl+a ` / ctrl+a ~) it
// stays live on the next pane.
func (a *App) projectPaneCycle(s core.State, c core.Command) core.StepResult {
	projKey := a.activeProjectWorkspaceKey(s)
	if projKey == "" && !a.settingBool(SetPanesCycleAnywhere) {
		a.say("open a project portal first (%s is off)", SetPanesCycleAnywhere)
		return core.Next(s)
	}
	owner, hasOwner := a.cycleOwner(s, c)
	inPortal := hasOwner && projKey != "" && projKey == owner.ID
	ws, set := a.cycleSetFor(s, c, owner, hasOwner, inPortal)
	if len(set.members) == 0 {
		a.say("no panes to cycle in %s", cycleSourceLabels[set.source])
		return core.Next(s)
	}
	curID := a.currentPaneID(s)
	if inPortal {
		curID = a.currentPortalPaneID(s, projKey)
	}
	cur := slices.IndexFunc(set.members, func(p data.Record) bool { return p.ID == curID })
	idx, ok := cycleTarget(cur, len(set.members), parseCycleDir(c.Args), c.Arg("to"), a.settingBool(SetPanesCycleWrap))
	if !ok {
		a.say("%s: at an end of %d (%s is off)", cycleSourceLabels[set.source], len(set.members), SetPanesCycleWrap)
		return core.Next(s)
	}
	next := set.members[idx]
	s = a.openCycledPane(s, c, projKey, inPortal, ws, next)
	a.say("%s", a.cycleStatus(set, idx, next))
	return core.Next(s)
}

// cycleSetFor is what a cycle walks: the owner project's set by the list
// argument or panes.cycle.source; with no project here, every pane the rail
// lists, in rail order, less the states panes.cycle.skipOutsideProject names.
func (a *App) cycleSetFor(s core.State, c core.Command, owner core.Ref, hasOwner, inPortal bool) (projectWorkspaceData, cycleSet) {
	if !hasOwner {
		return projectWorkspaceData{}, a.railCycleSet()
	}
	ws := a.cycleWorkspace(s, owner, inPortal)
	source := strings.TrimSpace(c.Arg("list"))
	if source == "" {
		source = a.cfg.Settings.String(SetPanesCycleSource, cycleSourceList)
	}
	return ws, a.cycleMembers(owner, ws, source)
}

// cycleWorkspace is the project's workspace data: the open portal's, or the
// owner's collected fresh.
func (a *App) cycleWorkspace(s core.State, owner core.Ref, inPortal bool) projectWorkspaceData {
	if inPortal {
		if _, ws, ok := a.resolveActiveProjectWorkspace(s); ok {
			return ws
		}
	}
	return a.collectProjectWorkspaceData(a.title(owner), &owner)
}

// openCycledPane opens the pane a cycle went to: in the open portal, in
// place (the nav following it); from a live terminal, live where panes show
// their screen (the route mode live); else at the route the openAt argument
// names (the Panes page's rows pass screen), else at its default route.
func (a *App) openCycledPane(s core.State, c core.Command, projKey string, inPortal bool, ws projectWorkspaceData, pane data.Record) core.State {
	wasLive := a.Engine.Mode(s) == ModeTerminal
	switch {
	case inPortal:
		retFocus := a.portalPaneReturnFocus(s, projKey)
		pc := a.projectCtrl()
		pc.setSection(projKey, "panes")
		pc.setOpenPageID(projKey, "")
		next := a.openProjectChildPaneInPlace(s, projKey, pane.ID, retFocus, wasLive)
		a.followCycleInNav(projKey, ws, pane.ID)
		return next
	case wasLive:
		return a.openRouteScreen(s, pane.Ref(), true)
	}
	return a.jumpRoute(a.dropModals(s), pane.Ref(), c.Arg("openAt"))
}

// projectSectionCycle cycles through the active Project Portal's left-nav
// sections from anywhere in the portal (including live terminals via ctrl+a g ]
// or ctrl+a g [).
func (a *App) projectSectionCycle(s core.State, c core.Command) core.StepResult {
	projKey := a.activeProjectWorkspaceKey(s)
	if projKey == "" {
		a.say("open a project portal first")
		return core.Next(s)
	}
	defs := a.projectNavSectionDefs()
	if len(defs) == 0 {
		return core.Next(s)
	}
	pc := a.projectCtrl()
	activeSec := pc.activeSection(projKey)
	curIdx := slices.IndexFunc(defs, func(d projectNavDef) bool { return d.Key == activeSec })
	nextIdx := cycleWrapIndex(curIdx, len(defs), parseCycleDir(c.Args))
	nextDef := defs[nextIdx]

	if a.Engine.Mode(s) == ModeTerminal || a.Engine.Mode(s) == ModePage {
		s = withMode(s, ModeNormal)
	}
	res := a.projectSectionSelect(s, core.Command{
		ID:   CmdProjectSectionSelect,
		Args: map[string]any{"section": nextDef.Key},
	})
	a.say("section %d/%d: %s", nextIdx+1, len(defs), nextDef.Label)
	return res
}
