package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
)

// The unified Work section: one Project Portal entry whose views are the
// bodies of the sections it replaces. Which body a view draws, which old
// section key lands on it and where focus enters are all rows of
// workViewSpecs; nothing below branches on a view.
const (
	projectWorkSection = "work"

	WorkViewOutline = "outline"
	WorkViewQueue   = "queue"
	WorkViewActive  = "active"
	WorkViewLanes   = "lanes"
	WorkViewThreads = "threads"

	CmdWorkViewCycle     = "work.view.cycle"
	CmdWorkViewSet       = "work.view.set"
	CmdWorkGroupingCycle = "work.grouping.cycle"
	CmdWorkGroupingSet   = "work.grouping.set"

	whenWorkSection = "facts.workSection"
)

// workViewSpec is one view of the Work section. Section is the section whose
// existing body the view draws. Routes lists the old section keys that land
// on the view (the first is the key the view falls back to when the unified
// nav is off). Extra views join the tab strip and the alt+v cycle only with
// work.showExtraViews on; alt+4, alt+5 and work.view.set always reach them. ActiveOnly filters the outline to active items.
type workViewSpec struct {
	ID, Label, Section string
	Routes             []string
	EntryFocus         string
	Outline            bool
	ActiveOnly         bool
	Extra              bool
}

var workViewSpecs = []workViewSpec{
	{ID: WorkViewOutline, Label: "Outline", Section: "tasks", Routes: []string{"tasks"}, EntryFocus: projectOutlineTree, Outline: true},
	{ID: WorkViewQueue, Label: "Queue", Section: projectQueueSection, Routes: []string{projectQueueSection}, EntryFocus: views.QueueListID},
	{ID: WorkViewActive, Label: "Active", Section: "tasks", EntryFocus: projectOutlineTree, Outline: true, ActiveOnly: true},
	{ID: WorkViewLanes, Label: "Lanes", Section: "lanes", Routes: []string{"lanes"}, EntryFocus: projectLanesTree, Extra: true},
	{ID: WorkViewThreads, Label: "Threads", Section: projectThreadsSection, Routes: []string{projectThreadsSection}, EntryFocus: views.ThreadsListID, Extra: true},
}

var workGroupingLabels = map[string]string{
	WorkGroupingDomainFeature: "Domain › Feature",
	WorkGroupingProjectTree:   "Project › Sub-Project",
	WorkGroupingQueue:         "Queue",
}

func lookupWorkView(id string) workViewSpec {
	for _, v := range workViewSpecs {
		if v.ID == id {
			return v
		}
	}
	return workViewSpecs[0]
}

func workViewIDs(includeExtra bool) []string {
	var out []string
	for _, v := range workViewSpecs {
		if includeExtra || !v.Extra {
			out = append(out, v.ID)
		}
	}
	return out
}

// workSectionState is the Work section's ephemeral session state, per
// project: the active view and the outline grouping. route is the App's
// section-key router, set when the Work handlers register.
type workSectionState struct {
	route    func(projectID, key string) string
	view     map[string]string
	grouping map[string]string
}

// routeWorkSectionKey maps a section key through the unified nav setting.
// On, the sections Work replaced resolve to Work plus the view that shows
// them; off, the Work key resolves back to the section of its current view.
// Every other key is returned unchanged, with curView.
func routeWorkSectionKey(unified bool, key, curView string) (section, view string) {
	if !unified {
		if key != projectWorkSection {
			return key, curView
		}
		for _, v := range workViewSpecs {
			if v.ID == curView && len(v.Routes) > 0 {
				return v.Routes[0], curView
			}
		}
		return workViewSpecs[0].Routes[0], curView
	}
	for _, v := range workViewSpecs {
		if slices.Contains(v.Routes, key) {
			return projectWorkSection, v.ID
		}
	}
	return key, curView
}

// routeWorkSection is what ProjectController.activeSection reads a stored
// section key through, so deep links, palette commands, pickers and state
// kept from before the setting changed all land on the right entry.
func (pc *ProjectController) routeWorkSection(projectID, key string) string {
	if pc == nil || pc.work.route == nil {
		return key
	}
	routed := pc.work.route(projectID, key)
	if routed != key && pc.sectionByProject != nil {
		pc.sectionByProject[projectID] = routed
	}
	return routed
}

func (a *App) routeWorkSection(projectID, key string) string {
	section, view := routeWorkSectionKey(a.unifiedWorkNavEnabled(), key, a.workView(projectID))
	if section != key {
		a.setWorkView(projectID, view)
	}
	return section
}

// workNavFocusSection is projectNavFocusSection for the unified nav: a nav
// focus that still names a replaced section resolves to Work, and a section
// header focus also selects that section's view.
func (a *App) workNavFocusSection(projectID, focusID string) (string, bool) {
	secKey, isNode := projectNavFocusSection(focusID)
	section, view := routeWorkSectionKey(a.unifiedWorkNavEnabled(), secKey, a.workView(projectID))
	if section != secKey && !isNode {
		a.setWorkView(projectID, view)
	}
	return section, isNode
}

// workFocusFacts are the facts the active space carries while focus is
// inside a Project Portal's Work section or an embedded queue. A binding on
// an outer scope (the Project tab's x, the Panes space keys) reads only its
// own and outer facts, so these tell it the key belongs to the content.
func (a *App) workFocusFacts(s core.State) map[string]any {
	key := a.activeProjectWorkspaceKey(s)
	if key == "" {
		return nil
	}
	focus := s.ActiveFrame().FocusID
	inWork := a.unifiedWorkNavEnabled() && a.projectCtrl().activeSection(key) == projectWorkSection &&
		focus == lookupWorkView(a.workView(key)).EntryFocus
	return map[string]any{"workSection": inWork, "queuePageActive": focus == views.QueueListID}
}

func (a *App) workView(projectID string) string {
	if a == nil || a.proj == nil {
		return WorkViewOutline
	}
	return lookupWorkView(a.proj.work.view[projectID]).ID
}

func (a *App) setWorkView(projectID, view string) {
	pc := a.projectCtrl()
	view = lookupWorkView(view).ID
	if a.workView(projectID) == view {
		return
	}
	if pc.work.view == nil {
		pc.work.view = map[string]string{}
	}
	pc.work.view[projectID] = view
	a.invalidateWorkOutline()
}

// workGrouping is the outline grouping of a project: the session's choice,
// or work.defaultGrouping until one is made.
func (a *App) workGrouping(projectID string) string {
	if a != nil && a.proj != nil {
		if g := a.proj.work.grouping[projectID]; slices.Contains(WorkGroupings, g) {
			return g
		}
	}
	return a.workDefaultGrouping()
}

func (a *App) setWorkGrouping(projectID, grouping string) {
	pc := a.projectCtrl()
	if pc.work.grouping == nil {
		pc.work.grouping = map[string]string{}
	}
	pc.work.grouping[projectID] = grouping
	a.invalidateWorkOutline()
}

func (a *App) invalidateWorkOutline() {
	if a.trees != nil {
		clear(a.trees.syncCache)
	}
	a.viewMemo.gen++
}

// --- specs, bindings, handlers ----------------------------------------------------

func workSectionCommandSpecs() []core.CommandSpec {
	dir := core.ParamSpec{Name: "dir", Type: core.ParamString, Enum: []string{"next", "prev"}, Default: "next", Description: "Cycle direction"}
	return []core.CommandSpec{
		{ID: CmdWorkViewCycle, Description: "Cycle the Project Portal Work section's view (outline, queue, active, and lanes and threads with work.showExtraViews)", Params: []core.ParamSpec{dir}},
		{ID: CmdWorkViewSet, Description: "Show one view of the Project Portal Work section (outline, queue, active, lanes, threads)", Params: []core.ParamSpec{
			{Name: "view", Type: core.ParamString, Enum: workViewIDs(true), Default: WorkViewOutline, Description: "Work view"},
		}},
		{ID: CmdWorkGroupingCycle, Description: "Cycle how the Work outline groups items (domain › feature, project tree, queue)", Params: []core.ParamSpec{dir}},
		{ID: CmdWorkGroupingSet, Description: "Set how the Work outline groups items", Params: []core.ParamSpec{
			{Name: "grouping", Type: core.ParamString, Enum: WorkGroupings, Default: WorkGroupingDomainFeature, Description: "Work outline grouping"},
		}},
	}
}

// workSectionBindings binds the Work keys on the Project Portal content
// scope, guarded on the Work section's own fact. Views cycle on alt+v (the
// "cycle view" key of the filter modes): plain v stays visual select and
// ( / ) stay the outline's own view cycle. The Queue view keeps its own b.
func workSectionBindings() []core.Binding {
	n := ModeNormal
	return append(workViewBindings(),
		when(with(bind(n, views.ScopeProjectContent, "b", CmdWorkGroupingCycle, "group work"), map[string]any{"dir": "next"}), whenWorkSection+" && facts.workGroupable"),
	)
}

func (a *App) registerWorkSection() {
	a.projectCtrl().work.route = a.routeWorkSection
	a.handle(CmdWorkViewCycle, func(s core.State, c core.Command) core.StepResult {
		projectID := a.workCommandProject(s)
		order := workViewIDs(a.workShowExtraViews())
		cur := a.workView(projectID)
		if !slices.Contains(order, cur) {
			cur = order[len(order)-1]
		}
		next, _ := traits.Cycle(order, cur, parseCycleDir(c.Args), true)
		return a.showWorkView(s, projectID, next)
	})
	a.handle(CmdWorkViewSet, func(s core.State, c core.Command) core.StepResult {
		raw := strings.ToLower(strings.TrimSpace(c.Arg("view")))
		if !slices.Contains(workViewIDs(true), raw) {
			a.say("unknown work view %q (use %s)", raw, strings.Join(workViewIDs(true), ", "))
			return core.Next(s)
		}
		return a.showWorkView(s, a.workCommandProject(s), raw)
	})
	a.handle(CmdWorkGroupingCycle, func(s core.State, c core.Command) core.StepResult {
		projectID := a.workCommandProject(s)
		next, _ := traits.Cycle(WorkGroupings, a.workGrouping(projectID), parseCycleDir(c.Args), true)
		return a.showWorkGrouping(s, projectID, next)
	})
	a.handle(CmdWorkGroupingSet, func(s core.State, c core.Command) core.StepResult {
		raw := strings.ToLower(strings.TrimSpace(c.Arg("grouping")))
		if !slices.Contains(WorkGroupings, raw) {
			a.say("unknown grouping %q (use %s)", raw, strings.Join(WorkGroupings, ", "))
			return core.Next(s)
		}
		return a.showWorkGrouping(s, a.workCommandProject(s), raw)
	})
}

func (a *App) workCommandProject(s core.State) string {
	if key := a.activeProjectWorkspaceKey(s); key != "" {
		return key
	}
	return a.projectCtrl().activeProjectKey
}

// showWorkView selects view on the project's Work section, opening the
// section when another one is showing, and moves focus into the view.
func (a *App) showWorkView(s core.State, projectID, view string) core.StepResult {
	spec := lookupWorkView(view)
	pc := a.projectCtrl()
	a.setWorkView(projectID, spec.ID)
	if !a.unifiedWorkNavEnabled() {
		// Without the Work entry a view is its own section.
		return a.projectSectionSelect(s, core.Command{ID: CmdProjectSectionSelect, Args: map[string]any{"section": spec.Section}})
	}
	if pc.activeSection(projectID) != projectWorkSection {
		a.applyProjectSectionSelection(pc, projectID, projectWorkSection)
	}
	a.viewMemo.gen++
	nodes := a.focusables(s)
	target := ""
	for _, n := range nodes {
		if n.region != views.ScopeProjectContent {
			continue
		}
		if n.id == spec.EntryFocus {
			target = n.id
			break
		}
		if target == "" {
			target = n.id
		}
	}
	if target != "" {
		s = withFocus(s, target)
	}
	a.say("work: %s · alt+v cycles", strings.ToLower(spec.Label))
	return core.Next(s)
}

func (a *App) showWorkGrouping(s core.State, projectID, grouping string) core.StepResult {
	a.setWorkGrouping(projectID, grouping)
	a.say("work grouped by %s · b cycles", workGroupingLabels[grouping])
	return core.Next(s)
}
