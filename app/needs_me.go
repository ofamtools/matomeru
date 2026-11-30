package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"weak"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

const (
	CmdWorkNeedsMeNext  = "work.needs_me.next"
	CmdWorkMarkReviewed = "work.mark_reviewed"
	// N is already new-note / previous-search-match; g e is free.
	WorkNeedsMeKey = "g e"
)

func needsMeCommandSpecs() []core.CommandSpec {
	reviewed := recordSpec(CmdWorkMarkReviewed, "I reviewed the selected work items", []string{data.KindTask}, "", "editing")
	reviewed.Params = workTaskParams()
	return []core.CommandSpec{
		spec(CmdWorkNeedsMeNext, "Go to the next item needing you, oldest first"), reviewed,
	}
}

func needsMeBindings() []core.Binding {
	return []core.Binding{bind(ModeNormal, "", WorkNeedsMeKey, CmdWorkNeedsMeNext, "next item needing you")}
}

func (a *App) registerNeedsMe() {
	// This cursor belongs to this app instance, not the store or a global. Keeping
	// the reference survives entries being inserted, removed, or reordered.
	var last core.Ref
	a.handle(CmdWorkNeedsMeNext, func(s core.State, _ core.Command) core.StepResult {
		entries, err := a.loadNeedsMe(a.workProjectScope(s))
		if err != nil {
			a.fail("load what needs me", err)
			return core.Next(s)
		}
		idx := nextNeedsMeIndex(entries, last)
		if idx < 0 {
			a.say("nothing needs you right now")
			return core.Next(s)
		}
		entry := entries[idx]
		last = entry.Ref
		a.say("%s · %s", entry.Title, entry.Reason)
		return core.Next(a.openNeedsMeEntry(s, entry))
	})
	a.handle(CmdWorkMarkReviewed, func(s core.State, c core.Command) core.StepResult {
		refs, selected, err := a.workTaskTargets(s, c)
		if err != nil {
			a.fail("mark reviewed", err)
			return core.Next(s)
		}
		if len(refs) == 0 {
			a.say("no work items selected")
			return core.Next(s)
		}
		cs, err := a.Store.MarkWorkReviewed(refs, a.now(), User)
		a.wrote("reviewed work", cs, err)
		if err == nil && selected {
			a.clearActiveVisual(s)
		}
		return core.Next(s)
	})
}

func nextNeedsMeIndex(entries []data.NeedsMeEntry, last core.Ref) int {
	start := -1
	for i, entry := range entries {
		if entry.Ref == last {
			start = i
			break
		}
	}
	for offset := 1; offset <= len(entries); offset++ {
		i := (start + offset) % len(entries)
		if entries[i].TargetID != "" {
			return i
		}
	}
	return -1
}

func (a *App) workProjectScope(s core.State) string {
	if project := a.activeProjectWorkspaceKey(s); project != "" {
		return strings.TrimPrefix(project, data.RefText(core.Ref{Kind: data.KindTask}))
	}
	return a.standaloneQueueProjectScope()
}

type needsMeKey struct {
	store   weak.Pointer[data.Store]
	project string
}

type needsMeSnapshot struct {
	rev int64
	in  data.NeedsMeInput
}

// needsMeCache holds the stored (not live) input per store and project scope,
// valid for one store revision. Weak keys keep closed stores collectable.
var needsMeCache = struct {
	sync.Mutex
	inputs map[needsMeKey]needsMeSnapshot
	loads  int // store reads, for tests
}{inputs: map[needsMeKey]needsMeSnapshot{}}

// loadNeedsMe loads the what-needs-me input globally (all tasks, questions,
// lanes, panes and their claim/track/about relations in one batch), narrows it
// to projectID when set, and caches that stored input per store revision.
// Live pane facts override stale stored state on each call without being
// written back or cached.
func (a *App) loadNeedsMe(projectID string) ([]data.NeedsMeEntry, error) {
	in, err := a.needsMeInput(projectID)
	if err != nil {
		return nil, err
	}
	in.Panes = slices.Clone(in.Panes)
	for i, pane := range in.Panes {
		state, pt, pending := a.effectiveHookState(pane.ID)
		if state == "" {
			continue
		}
		pane.Fields = maps.Clone(pane.Fields)
		pane.Fields["runStatus"] = state
		if pt != nil && !pt.LastEventAt.IsZero() {
			pane.UpdatedAt = pt.LastEventAt
		}
		if len(pending) > 0 {
			pane.UpdatedAt = pending[0].CreatedAt
		}
		in.Panes[i] = pane
	}
	return data.NeedsMe(in), nil
}

func (a *App) needsMeInput(projectID string) (data.NeedsMeInput, error) {
	rev := a.storeRev()
	key := needsMeKey{store: weak.Make(a.Store), project: projectID}
	needsMeCache.Lock()
	defer needsMeCache.Unlock()
	if cached, ok := needsMeCache.inputs[key]; ok && cached.rev == rev {
		return cached.in, nil
	}
	for old := range needsMeCache.inputs {
		if old.store.Value() == nil {
			delete(needsMeCache.inputs, old)
		}
	}
	needsMeCache.loads++
	var in data.NeedsMeInput
	for _, source := range []struct {
		kind string
		dest *[]data.Record
	}{
		{data.KindTask, &in.Tasks}, {data.KindQuestion, &in.Questions},
		{data.KindLane, &in.Lanes}, {data.KindPane, &in.Panes},
	} {
		result, err := a.Store.Query(data.Query{Kind: source.kind})
		if err != nil {
			return in, err
		}
		*source.dest = result.Items
	}
	rels, err := a.Store.RelationsOfKinds(data.RelClaim, data.RelTrack, data.RelAbout)
	if err != nil {
		return in, err
	}
	in.Relations = rels
	if projectID != "" {
		in = a.scopeNeedsMe(in, projectID)
	}
	needsMeCache.inputs[key] = needsMeSnapshot{rev: rev, in: in}
	return in, nil
}

func (a *App) scopeNeedsMe(in data.NeedsMeInput, projectID string) data.NeedsMeInput {
	out := data.NeedsMeInput{Relations: in.Relations}
	tasks := map[core.Ref]bool{}
	for _, task := range in.Tasks {
		if a.Store.RootProjectID(task.ID) == projectID {
			tasks[task.Ref()] = true
			out.Tasks = append(out.Tasks, task)
		}
	}
	scope := needsMeScope{projectID: projectID, tasks: tasks, relations: in.Relations}
	panes := scope.dispatchedPanes(out.Tasks)
	for _, lane := range in.Lanes {
		if !scope.linked(lane, data.RelTrack) {
			continue
		}
		out.Lanes = append(out.Lanes, lane)
		scope.addClaimedPanes(panes, lane)
	}
	for _, q := range in.Questions {
		if scope.linked(q, data.RelAbout) {
			out.Questions = append(out.Questions, q)
		}
	}
	for _, pane := range in.Panes {
		if panes[pane.ID] || scope.linked(pane, data.RelAbout) {
			out.Panes = append(out.Panes, pane)
		}
	}
	return out
}

// needsMeScope decides which records belong to one project: those that point
// at an in-scope task, name the project, or relate to an in-scope task.
type needsMeScope struct {
	projectID string
	tasks     map[core.Ref]bool
	relations []data.Relation
}

func (sc needsMeScope) linked(rec data.Record, relation string) bool {
	if task, _ := rec.RefField("task"); sc.tasks[task] {
		return true
	}
	if project, _ := rec.RefField("project"); project.ID == sc.projectID {
		return true
	}
	for _, rel := range sc.relations {
		if rel.Kind == relation && ((rel.From == rec.Ref() && sc.tasks[rel.To]) || (rel.To == rec.Ref() && sc.tasks[rel.From])) {
			return true
		}
	}
	return false
}

func (sc needsMeScope) dispatchedPanes(tasks []data.Record) map[string]bool {
	panes := map[string]bool{}
	for _, task := range tasks {
		if pane, ok := task.RefField("agentDispatchedPane"); ok {
			panes[pane.ID] = true
		}
	}
	return panes
}

func (sc needsMeScope) addClaimedPanes(panes map[string]bool, lane data.Record) {
	for _, rel := range sc.relations {
		if rel.From == lane.Ref() && rel.Kind == data.RelClaim && data.IsPaneRef(rel.To) {
			panes[rel.To.ID] = true
		}
	}
}

func (a *App) openNeedsMeEntry(s core.State, entry data.NeedsMeEntry) core.State {
	if entry.TargetID == "" {
		a.say("%s · no pane or lane linked yet", entry.Title)
		return s
	}
	routes := map[string]func(core.State, string) core.State{
		data.KindPane:     func(st core.State, id string) core.State { return a.jumpToPane(st, id, false) },
		data.KindQuestion: a.openNeedsMeQuestion,
		data.KindLane:     a.openNeedsMeLane,
	}
	if route := routes[entry.TargetKind]; route != nil {
		return route(s, entry.TargetID)
	}
	return s
}

func (a *App) openNeedsMeQuestion(s core.State, id string) core.State {
	ref := core.Ref{Kind: data.KindQuestion, ID: id}
	question, err := a.Store.Get(ref)
	if err != nil {
		a.fail("open question", err)
		return s
	}
	if page, ok := question.RefField("page"); ok && page.ID != "" {
		next := a.jumpToPage(s, page.ID)
		a.viewMemo.gen++
		if card := question.Text("cardId"); card != "" {
			root := a.View(next)
			if node := root.Find(card); node != nil && node.Focusable {
				return withFocus(next, card)
			}
		}
		return next
	}
	return a.show(s, ref)
}

func (a *App) openNeedsMeLane(s core.State, id string) core.State {
	ref := core.Ref{Kind: data.KindLane, ID: id}
	claims, err := a.Store.Related(ref, data.RelClaim, data.Outgoing)
	if err != nil {
		a.fail("open review lane", err)
		return s
	}
	for _, claim := range claims {
		if data.IsPaneRef(claim.To) {
			pane, err := a.Store.Get(claim.To)
			if err == nil && !pane.IsArchived() {
				return a.jumpToPane(s, claim.To.ID, false)
			}
		}
	}
	return a.show(s, ref)
}

func workTaskParams() []core.ParamSpec {
	return []core.ParamSpec{
		{Name: "id", Type: core.ParamString, Description: "task ID; default is the current selection"},
		{Name: "ids", Type: core.ParamList, Repeatable: true, Description: "task IDs to change together"},
	}
}

func (a *App) workTaskTargets(s core.State, c core.Command) ([]core.Ref, bool, error) {
	var ids []string
	var err error
	if raw := c.Args["ids"]; raw != nil {
		ids, err = lineageTaskIDs(raw)
		if err != nil {
			return nil, false, err
		}
	}
	if id := strings.TrimSpace(c.Arg("id")); id != "" {
		ids = append(ids, id)
	}
	if len(ids) > 0 {
		refs := make([]core.Ref, 0, len(ids))
		for _, id := range ids {
			id, err = lineageTaskID(id)
			if err != nil {
				return nil, false, err
			}
			refs = append(refs, core.Ref{Kind: data.KindTask, ID: id})
		}
		return refs, false, nil
	}
	refs, selected := a.targetRefs(s, c)
	for _, ref := range refs {
		if !data.IsTaskRef(ref) {
			return nil, false, fmt.Errorf("select work items")
		}
	}
	return refs, selected, nil
}
