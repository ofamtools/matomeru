package app

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// The pane cycle list: a project's owner-ordered list of panes, stored as
// the relation task -cycle-> pane (data/nouns/task.json), in relation
// position order. project.pane.cycle walks it; record.relation.toggle,
// record.relation.move and record.relation.clear (through the composed
// pane.cycle.* and project.cycle.* verbs in defaults/verbs) change it; the
// project's Show page lists it in its "Cycle list" section.
const relCycle = "cycle"

// Settings of the pane cycle (defaults/settings/panes.json, projects.json).
const (
	SetPanesCycleSource           = "panes.cycle.source"
	SetPanesCycleSkip             = "panes.cycle.skip"
	SetPanesCycleWrap             = "panes.cycle.wrap"
	SetPanesCycleAnywhere         = "panes.cycle.anywhere"
	SetProjectsPaneCycleNavFollow = "projects.paneCycle.navFollows"
	// SetPanesCycleSkipOutsideProject: the states the walk over every rail
	// pane steps over when no project is here.
	SetPanesCycleSkipOutsideProject = "panes.cycle.skipOutsideProject"
	// SetPanesCycleAddOnPin: pinning a pane also adds it to its project's
	// cycle list (a guarded step of the composed verb pane.togglePin.cycleAdd,
	// defaults/verbs/panes.json).
	SetPanesCycleAddOnPin = "panes.cycle.addOnPin"
)

// Sources of the cycle set (panes.cycle.source, or the list argument).
const (
	cycleSourceList   = "list"
	cycleSourceNav    = "nav"
	cycleSourcePinned = "pinned"
	cycleSourceRail   = "rail" // every rail pane: no project here
)

// Facts every context carries (App.Shell.AppFacts): the pane the user is on
// and the project that pane, or the open Project Portal, belongs to, each a
// "kind:id" ref or "". Binding rows and composed verbs read them as
// "$facts.currentPane" and "$facts.currentProject".
const (
	factCurrentPane    = "currentPane"
	factCurrentProject = "currentProject"
)

// cycleSourceLabels is what the status line calls each source's walk.
var cycleSourceLabels = map[string]string{
	cycleSourceList:   "cycle",
	cycleSourceNav:    "panes in nav order",
	cycleSourcePinned: "pinned panes",
	cycleSourceRail:   "panes in rail order",
}

// cycleSet is the panes one cycle walks: the members, in order, after the
// skipped ones were left out.
type cycleSet struct {
	source  string
	members []data.Record
	skipped int
	note    string // why this set: "cycle list empty", "no project here"
}

// withCurrentPaneFacts adds factCurrentPane and factCurrentProject to the
// app facts.
func (a *App) withCurrentPaneFacts(s core.State, facts map[string]any) map[string]any {
	pane := a.currentPaneID(s)
	facts[factCurrentPane] = ""
	if pane != "" {
		facts[factCurrentPane] = data.RefText(core.Ref{Kind: data.KindPane, ID: pane})
	}
	facts[factCurrentProject] = ""
	if proj, ok := a.currentProject(s, pane); ok {
		facts[factCurrentProject] = data.RefText(proj)
	}
	return facts
}

// appFacts is the app context frame's facts (none without a shell).
func (a *App) appFacts(s core.State) map[string]any {
	if a.Shell == nil || a.Shell.AppFacts == nil {
		return nil
	}
	return a.Shell.AppFacts(s)
}

// currentPaneID is the pane the user is on: the focused row's pane (read
// from the last drawn view: the facts are asked while a view is built), else
// the pane a Project Portal shows, else the Panes page's selected pane.
func (a *App) currentPaneID(s core.State) string {
	kinds := a.cycleMemberKinds()
	for _, f := range ui.ContextChain(a.viewMemo.memo, s.ActiveFrame().FocusID, nil) {
		if f.Subject != nil && f.Subject.ID != "" && slices.Contains(kinds, f.Subject.Kind) {
			return f.Subject.ID
		}
	}
	return a.activeChildPaneID(s)
}

// cycleMemberKinds is the kinds a cycle list holds: the target kinds the
// task noun declares for its cycle relation (data/nouns/task.json).
func (a *App) cycleMemberKinds() []string {
	for _, rel := range a.schema(data.KindTask).Relations {
		if rel.Kind == relCycle {
			return rel.TargetKinds
		}
	}
	return nil
}

// currentProject is the project the user is in: the open Project Portal's
// (or the Panes page's selected project header's), else the project of the
// pane paneID (its task's root task).
func (a *App) currentProject(s core.State, paneID string) (core.Ref, bool) {
	if projKey := a.activeProjectWorkspaceKey(s); projKey != "" && !strings.HasPrefix(projKey, "group:") {
		return core.Ref{Kind: data.KindTask, ID: projKey}, true
	}
	if paneID == "" || a.Store == nil {
		return core.Ref{}, false
	}
	return a.paneProject(paneID)
}

// paneOwnerCache is the project of the last pane asked about, at a store
// revision: the facts ask on every key.
type paneOwnerCache struct {
	pane  string
	rev   int64
	owner core.Ref
}

// paneProject is the project of a pane, read again only when the store moved.
func (a *App) paneProject(paneID string) (core.Ref, bool) {
	rev := a.storeRev()
	cache := &a.projectCtrl().paneOwner
	if cache.pane == paneID && cache.rev == rev {
		return cache.owner, cache.owner.ID != ""
	}
	owner := core.Ref{}
	if pane, err := a.Store.Get(core.Ref{Kind: data.KindPane, ID: paneID}); err == nil && pane != nil {
		if _, ref := a.resolvePaneProject(*pane); ref != nil {
			owner = *ref
		}
	}
	*cache = paneOwnerCache{pane: paneID, rev: rev, owner: owner}
	return owner, owner.ID != ""
}

// cycleOwner is the project whose panes a cycle walks: the project argument,
// else the current project.
func (a *App) cycleOwner(s core.State, c core.Command) (core.Ref, bool) {
	if ref, ok := relationEndArg(c.Args["project"], nil); ok {
		return ref, true
	}
	if id := strings.TrimSpace(c.Arg("project")); id != "" {
		return core.Ref{Kind: data.KindTask, ID: id}, true
	}
	return a.currentProject(s, a.currentPaneID(s))
}

// cycleSourceOrder is the sources tried for a configured source: the source,
// then the project's nav order (the nav always lists the project's panes).
func cycleSourceOrder(source string) []string {
	if _, ok := cycleSourceLabels[source]; !ok || source == cycleSourceNav {
		return []string{cycleSourceNav}
	}
	return []string{source, cycleSourceNav}
}

// cycleMembers builds the cycle set of owner: the first source in
// cycleSourceOrder with an unskipped member.
func (a *App) cycleMembers(owner core.Ref, ws projectWorkspaceData, source string) cycleSet {
	order := cycleSourceOrder(source)
	set := cycleSet{source: order[0]}
	for i, src := range order {
		members, skipped := a.skipCycleMembers(a.cycleSource(src, owner, ws))
		set = cycleSet{source: src, members: members, skipped: skipped}
		if i > 0 {
			set.note = "cycle list empty"
		}
		if len(members) > 0 {
			break
		}
	}
	return set
}

// cycleSource reads one source's members, in order, skipped ones included.
func (a *App) cycleSource(source string, owner core.Ref, ws projectWorkspaceData) []data.Record {
	switch source {
	case cycleSourceList:
		recs, err := a.Store.RelatedRecords(owner, relCycle, data.Outgoing)
		if err != nil {
			a.fail("cycle list", err)
		}
		return recs
	case cycleSourcePinned:
		return a.pinnedCycleMembers(ws)
	}
	return navDrawingOrder(data.BuildTree(ws.panes, "parentPane", "", a.treeIncludesArchived(data.KindPane)))
}

// pinnedCycleMembers is the project's pinned panes in pin order, else every
// pinned pane.
func (a *App) pinnedCycleMembers(ws projectWorkspaceData) []data.Record {
	pinned := a.pinnedPanes()
	inProject := slices.DeleteFunc(slices.Clone(pinned), func(p data.Record) bool {
		return !slices.ContainsFunc(ws.panes, func(w data.Record) bool { return w.ID == p.ID })
	})
	if len(inProject) > 0 {
		return inProject
	}
	return pinned
}

// navDrawingOrder flattens a tree depth-first: the order the nav draws its
// rows, each parent before its children.
func navDrawingOrder(nodes []data.TreeNode) []data.Record {
	var out []data.Record
	for _, n := range nodes {
		out = append(out, n.Record)
		out = append(out, navDrawingOrder(n.Children)...)
	}
	return out
}

// skipCycleMembers leaves out the members in a state panes.cycle.skip names,
// keeping the order, and counts them.
func (a *App) skipCycleMembers(recs []data.Record) ([]data.Record, int) {
	return a.skipStates(recs, a.cfg.Settings.Strings(SetPanesCycleSkip, []string{"archived", "snoozed"}))
}

// railCycleSet is every pane the rail lists, in rail order, less the states
// panes.cycle.skipOutsideProject names: the walk when no project is here.
func (a *App) railCycleSet() cycleSet {
	states := a.cfg.Settings.Strings(SetPanesCycleSkipOutsideProject, []string{"archived", "snoozed", "dead", "exited"})
	members, skipped := a.skipStates(a.loadRailDurablePanes(), states)
	return cycleSet{source: cycleSourceRail, members: members, skipped: skipped, note: "no project here"}
}

// skipStates leaves out the records in one of states, keeping the order, and
// counts them.
func (a *App) skipStates(recs []data.Record, states []string) ([]data.Record, int) {
	out := make([]data.Record, 0, len(recs))
	for _, rec := range recs {
		if !slices.ContainsFunc(states, func(st string) bool { return a.recordInState(rec, st) }) {
			out = append(out, rec)
		}
	}
	return out, len(recs) - len(out)
}

// recordStates are the states every record has (the universal archive and
// snooze properties); any other state names a value of one of the record's
// enum fields (dead, exited, deprecated on a pane).
var recordStates = map[string]func(a *App, rec data.Record) bool{
	"archived": func(_ *App, rec data.Record) bool { return rec.IsArchived() },
	"snoozed":  func(a *App, rec data.Record) bool { return rec.IsSnoozed(a.now()) },
}

func (a *App) recordInState(rec data.Record, state string) bool {
	state = strings.TrimSpace(state)
	if is := recordStates[state]; is != nil {
		return is(a, rec)
	}
	for _, f := range a.schema(rec.Kind).Fields {
		if len(f.Enum) > 0 && state != "" && rec.Text(f.Name) == state {
			return true
		}
	}
	return false
}

// cycleTarget is the index the cycle goes to among n members from cur (-1:
// the current pane is not a member): to first or last, else one step in dir,
// wrapping at the ends when wrap is on. ok is false at an edge without wrap.
func cycleTarget(cur, n, dir int, to string, wrap bool) (int, bool) {
	switch to {
	case "first":
		return 0, true
	case "last":
		return n - 1, true
	}
	if cur < 0 || wrap {
		return cycleWrapIndex(cur, n, dir), true
	}
	next := cur + dir
	return next, next >= 0 && next < n
}

// cycleStatus is the status line after a cycle: which set it walked, the
// position, the pane, and what was left out.
func (a *App) cycleStatus(set cycleSet, idx int, pane data.Record) string {
	line := fmt.Sprintf("%s %d/%d: %s", cycleSourceLabels[set.source], idx+1, len(set.members), views.Title(a.schema(data.KindPane), pane))
	if set.note != "" {
		line += " · " + set.note
	}
	if set.skipped > 0 {
		line += fmt.Sprintf(" · %d skipped", set.skipped)
	}
	return line
}

// followCycleInNav puts the Project Portal nav's cursor on the cycled pane's
// row (projects.paneCycle.navFollows): the Panes section and the pane's
// ancestors open so the row is drawn. A pane the nav does not list, or the
// setting off, leaves the cursor on the Panes section header.
func (a *App) followCycleInNav(projKey string, ws projectWorkspaceData, paneID string) {
	byID := make(map[string]data.Record, len(ws.panes))
	for _, p := range ws.panes {
		byID[p.ID] = p
	}
	if _, listed := byID[paneID]; !listed || !a.settingBool(SetProjectsPaneCycleNavFollow) {
		a.syncProjectNavPointer("panes")
		return
	}
	pc := a.projectCtrl()
	pc.setNavSectionExpanded(projKey, "panes", true)
	seen := map[string]bool{paneID: true}
	for cur := byID[paneID]; ; {
		parent, ok := cur.RefField("parentPane")
		next, listed := byID[parent.ID]
		if !ok || !listed || seen[parent.ID] {
			break
		}
		seen[parent.ID] = true
		pc.setNavNodeExpanded(projKey, "panes."+parent.ID, true)
		cur = next
	}
	a.syncProjectNavFocus(projectNavNodePrefix + "panes." + paneID)
}
