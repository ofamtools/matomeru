package app

import (
	"strings"
	"sync"
	"weak"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

// CmdWorkExtraOpen opens the focused Extras row's target: a lane's claimed
// pane (or the lane itself) or a source's record.
const CmdWorkExtraOpen = "work.extra.open"

// whenWorkExtra is the guard of every Extras-only key; edit keys carry its
// negation so they never fire on a virtual Extras row.
const whenWorkExtra = "facts.isTree && facts.workExtra"

func workExtrasCommandSpecs() []core.CommandSpec {
	return []core.CommandSpec{spec(CmdWorkExtraOpen, "Open the focused Extras row: a lane's claimed pane, or the source a work item was refined from")}
}

func workExtrasBindings() []core.Binding {
	openable := " && facts.workExtraKind != \"header\""
	return []core.Binding{
		hidden(when(bind(ModeNormal, views.ScopeIndex, "enter", CmdWorkExtraOpen, "open"), whenWorkExtra+openable)),
		when(bind(ModeOutline, "", "enter", CmdWorkExtraOpen, "open"), "facts.workExtra"+openable),
	}
}

func (a *App) registerWorkExtras() { a.handle(CmdWorkExtraOpen, a.workExtraOpen) }

type workExtrasSnapshot struct {
	rev    int64
	extras map[string]data.WorkExtras
}

// One batch per store revision, shared by every outline, like workMarkLanes.
var workExtrasCache = struct {
	sync.Mutex
	stores map[weak.Pointer[data.Store]]workExtrasSnapshot
}{stores: map[weak.Pointer[data.Store]]workExtrasSnapshot{}}

func (a *App) workExtras() map[string]data.WorkExtras {
	if a == nil || a.Store == nil {
		return nil
	}
	rev := a.storeRev()
	key := weak.Make(a.Store)
	workExtrasCache.Lock()
	defer workExtrasCache.Unlock()
	if cached, ok := workExtrasCache.stores[key]; ok && cached.rev == rev {
		return cached.extras
	}
	for old := range workExtrasCache.stores {
		if old.Value() == nil {
			delete(workExtrasCache.stores, old)
		}
	}
	// A failed read also occupies the revision, so it never retries per row.
	extras, _ := data.WorkExtrasFor(a.Store)
	workExtrasCache.stores[key] = workExtrasSnapshot{rev: rev, extras: extras}
	return extras
}

// workExtrasEnabled reports whether t opens the Extras drawer rather than
// only the note thread.
func (a *App) workExtrasEnabled() bool {
	return a.inlineNoteThreadsEnabled() && a.workShowExtrasInline()
}

func (a *App) workExtrasOf(taskID string) data.WorkExtras {
	if !a.workExtrasEnabled() {
		return data.WorkExtras{}
	}
	return a.workExtras()[taskID]
}

// applyWorkExtras adds the Extras facts and the collapsed count chip, which
// data.WorkExtrasBadgeRules project from those facts.
func (a *App) applyWorkExtras(rec data.Record, nd *tree.Node) {
	if nd == nil {
		return
	}
	x := a.workExtrasOf(rec.ID)
	if nd.Facts == nil {
		nd.Facts = map[string]any{}
	}
	nd.Facts["workExtrasInline"] = a.workExtrasEnabled()
	nd.Facts["extraLaneCount"] = x.LaneCount()
	nd.Facts["extraSourceCount"] = len(x.Sources)
	nd.Facts["hasExtras"] = x.LaneCount() > 0 || len(x.Sources) > 0
	for _, rule := range data.WorkExtrasBadgeRules() {
		if show, err := views.EvalExpr(rule.When, nd.Facts); err == nil && show {
			nd.Badges = append(nd.Badges, ui.Badge{Text: views.ExpandFactText(rule.Text, nd.Facts), Tone: rule.Tone})
		}
	}
}

// taskDrawerRows are the child rows t opens under a task: the Extras drawer
// with the setting on, the plain note thread otherwise.
func (a *App) taskDrawerRows(taskID string, noteNodes []tree.Node) []tree.Node {
	if !a.workExtrasEnabled() {
		return noteNodes
	}
	return views.WorkExtrasNodes(taskID, a.workExtrasOf(taskID), noteNodes)
}

// taskDrawerEmpty reports whether t has nothing to open under the task.
func (a *App) taskDrawerEmpty(taskID string, notes int) bool {
	x := a.workExtrasOf(taskID)
	return notes == 0 && len(x.Lanes) == 0 && len(x.Sources) == 0
}

// taskDrawerHasRows reads a built task row's facts: notes or Extras.
func taskDrawerHasRows(nd tree.Node) bool {
	return nd.Facts["hasNotes"] == true || nd.Facts["hasExtras"] == true
}

// taskOfTreeRow maps a focused tree row to its task, and to its note when it
// is a thread note. found is false for a note row with no parent task.
func taskOfTreeRow(row tree.VisibleRow) (taskID, noteID string, found bool) {
	pid := threadNoteParentTaskID(row)
	group, virtual := data.ParseWorkGroupID(row.ID)
	switch {
	case virtual:
		// An "also here" row is its item; a header is no task.
		return group.ItemID, "", group.Kind == data.WorkGroupAlias
	case isWorkExtraRow(row):
		return pid, "", true
	case isThreadNoteRow(row):
		nid, _ := strings.CutPrefix(row.ID, threadNoteIDPrefix)
		return pid, nid, pid != ""
	}
	return row.ID, "", true
}

func isWorkExtraRow(row tree.VisibleRow) bool {
	return row.Node.Facts["workExtra"] == true
}

// isTaskDrawerRow reports a virtual row t opened: a thread note or an Extra.
func isTaskDrawerRow(row tree.VisibleRow) bool { return isThreadNoteRow(row) || isWorkExtraRow(row) }

func (a *App) workExtraOpen(s core.State, _ core.Command) core.StepResult {
	tm, _, _, _, ok := a.activeTree(s)
	if !ok {
		return core.Next(s)
	}
	row, has := focusedRecordRow(tm)
	if !has || !isWorkExtraRow(row) {
		a.say("focus an Extras row")
		return core.Next(s)
	}
	return core.Next(a.openWorkExtraRow(s, row.Node))
}

func (a *App) openWorkExtraRow(s core.State, nd tree.Node) core.State {
	paneID, _ := nd.Facts["paneID"].(string)
	if nd.Facts["workExtraKind"] == views.WorkExtraKindLane && paneID != "" {
		if pane, err := a.Store.Get(core.Ref{Kind: data.KindPane, ID: paneID}); err == nil && pane != nil {
			return a.jumpRoute(s, pane.Ref(), "")
		}
	}
	if nd.Ref == nil {
		return s
	}
	return a.show(s, *nd.Ref)
}
