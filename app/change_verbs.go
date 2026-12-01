package app

import (
	"fmt"
	"strconv"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/toast"
)

// The verbs of the change noun. Each takes the change from its number
// argument, the command's target or the focused change record.
const (
	CmdChangePick   = "change.pick"
	CmdChangeList   = "change.list"
	CmdChangeShow   = "change.show"
	CmdChangeOpen   = "change.open"
	CmdChangeUndo   = "change.undo"
	CmdChangeUndoTo = "change.undo_to"
	CmdChangeRedo   = "change.redo"
	CmdChangeYank   = "change.yank"
)

func changeSpecs() []core.CommandSpec {
	number := []core.ParamSpec{{Name: "number", Type: core.ParamInt, Description: "change set number (default: the focused change)"}}
	onLater := core.ParamSpec{Name: "onLater", Type: core.ParamString, Enum: data.UndoOnLaterValues(),
		Description: "what to do with a field a later change also wrote (default: the undo.onLater setting)"}
	withNumber := func(sp core.CommandSpec, extra ...core.ParamSpec) core.CommandSpec {
		sp.Params = append(append([]core.ParamSpec{}, number...), extra...)
		return sp
	}
	kinds := []string{KindChange}
	return []core.CommandSpec{
		spec(CmdChangePick, "Pick a change to undo, redo or undo back to (every change set, this page's first)"),
		spec(CmdChangeList, "List every change, newest first"),
		withNumber(recordSpec(CmdChangeShow, "Show the change: who, when, every field change old → new, conflicts", kinds, "")),
		withNumber(recordSpec(CmdChangeOpen, "Open the first record the change touched", kinds, "")),
		withNumber(recordSpec(CmdChangeUndo, "Undo this change alone; later changes stay (fields they wrote again are kept and reported)", kinds, "", "editing"), onLater),
		withNumber(recordSpec(CmdChangeUndoTo, "Undo back to this change: it and every later change of the same actor, newest first", kinds, "", "editing"), onLater),
		withNumber(recordSpec(CmdChangeRedo, "Redo what an undo of this change took back (or redo this undo)", kinds, "", "editing"), onLater),
		withNumber(recordSpec(CmdChangeYank, "Yank the change as Markdown", kinds, "")),
	}
}

// registerChangeVerbs registers the change verbs. They run in process: an
// undo is written as the TUI's user (so u and ctrl+r see it) and reports
// what it kept on the status line; show, open and list navigate.
func (a *App) registerChangeVerbs() {
	a.handle(CmdChangePick, a.changePick)
	a.handle(CmdChangeList, func(s core.State, _ core.Command) core.StepResult {
		return core.Next(a.openKindIndex(s, KindChange, routeSchemeIndex))
	})
	a.handle(CmdChangeShow, a.withChange(func(s core.State, n int64) core.State {
		return a.show(s, core.Ref{Kind: KindChange, ID: strconv.FormatInt(n, 10)})
	}))
	a.handle(CmdChangeOpen, a.withChange(a.openChangeTarget))
	a.handle(CmdChangeUndo, a.changeUndoVerb(a.changeUndo))
	a.handle(CmdChangeUndoTo, a.changeUndoVerb(a.changeUndoTo))
	a.handle(CmdChangeRedo, a.changeUndoVerb(a.changeRedo))
	a.handle(CmdChangeYank, a.withChange(func(s core.State, n int64) core.State {
		if text, err := a.changeMarkdown(n); err != nil {
			a.fail("yank change", err)
		} else {
			a.yank(text, fmt.Sprintf("change #%d", n))
		}
		return s
	}))
}

// changeNumber resolves the change a command acts on.
func (a *App) changeNumber(s core.State, c core.Command) (int64, bool) {
	if raw, ok := c.Args["number"]; ok && raw != nil {
		if n, err := strconv.ParseInt(strings.TrimPrefix(fmt.Sprint(raw), "#"), 10, 64); err == nil && n > 0 {
			return n, true
		}
	}
	refs, _ := a.targetRefs(s, c)
	if c.Target != nil {
		refs = append([]core.Ref{*c.Target}, refs...)
	}
	for _, ref := range refs {
		if ref.Kind != KindChange {
			continue
		}
		if n, err := strconv.ParseInt(ref.ID, 10, 64); err == nil {
			return n, true
		}
	}
	return 0, false
}

func (a *App) withChange(fn func(core.State, int64) core.State) func(core.State, core.Command) core.StepResult {
	return a.withChangeCommand(func(s core.State, _ core.Command, n int64) core.State { return fn(s, n) })
}

type changeUndoFunc func(n int64, onLater string, origin UndoOrigin) ([]data.UndoResult, error)

func (a *App) changeUndoVerb(do changeUndoFunc) func(core.State, core.Command) core.StepResult {
	return a.withChangeCommand(func(s core.State, c core.Command, n int64) core.State {
		onLater := strings.TrimSpace(c.Arg("onLater"))
		if onLater == "" {
			onLater = a.undoOnLater()
		}
		res, err := do(n, onLater, a.captureUndoContext(s))
		a.reportChangeUndo(res, err)
		return s
	})
}

func (a *App) withChangeCommand(fn func(core.State, core.Command, int64) core.State) func(core.State, core.Command) core.StepResult {
	return func(s core.State, c core.Command) core.StepResult {
		n, ok := a.changeNumber(s, c)
		if !ok {
			a.say("no change here: give a change number or focus a change (g - picks one)")
			return core.Next(s)
		}
		return core.Next(fn(s, c, n))
	}
}

func (a *App) changeUndo(n int64, onLater string, origin UndoOrigin) ([]data.UndoResult, error) {
	res, err := a.Store.UndoChangeSetWith(n, User, onLater)
	a.noteRedoOrigin(res, origin)
	return []data.UndoResult{res}, err
}

func (a *App) changeUndoTo(n int64, onLater string, origin UndoOrigin) ([]data.UndoResult, error) {
	out, err := a.Store.UndoTo(n, User, onLater)
	for _, res := range out {
		a.noteRedoOrigin(res, origin)
	}
	return out, err
}

func (a *App) changeRedo(n int64, onLater string, _ UndoOrigin) ([]data.UndoResult, error) {
	res, err := a.Store.RedoChangeSetWith(n, User, onLater)
	return []data.UndoResult{res}, err
}

// noteRedoOrigin lets ctrl+r on this page redo an undo made from the picker.
func (a *App) noteRedoOrigin(res data.UndoResult, origin UndoOrigin) {
	if res.ChangeSet != nil {
		a.undoCtrlOrInit().redoOrigins[res.ChangeSet.Number] = origin
	}
}

// reportChangeUndo puts what a targeted undo or redo did on the status line:
// the last change set it wrote, how many it wrote, and what it kept.
func (a *App) reportChangeUndo(results []data.UndoResult, err error) {
	var last *data.ChangeSet
	var kept []data.Conflict
	written := 0
	for _, r := range results {
		if r.ChangeSet != nil {
			last, written = r.ChangeSet, written+1
		}
		kept = append(kept, r.Kept...)
	}
	a.finishUndo(last, err, last != nil && last.Action == "redo")
	if err != nil || last == nil {
		return
	}
	if written > 1 {
		a.say("%s · %d undos", a.status, written)
	}
	if len(kept) > len(keptConflicts(last)) && !strings.Contains(a.status, "kept") {
		a.say("%s · kept %d changed later: %s", a.status, len(kept), kept[0].Message)
		a.pushToast(a.status, toast.Info)
	}
}

// openChangeTarget opens the first record the change touched.
func (a *App) openChangeTarget(s core.State, n int64) core.State {
	cs, err := a.Store.ChangeSet(n)
	if err != nil {
		a.fail("open change", err)
		return s
	}
	for _, t := range cs.Targets() {
		if _, err := a.Store.Get(t.Ref); err == nil {
			return a.openRecordTarget(s, t.Ref)
		}
	}
	a.say("change #%d touched no record that still exists", n)
	return s
}

// changeMarkdown renders a change set as Markdown for yank.
func (a *App) changeMarkdown(n int64) (string, error) {
	cs, err := a.Store.ChangeSet(n)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## #%d %s\n\n", cs.Number, changeSummary(*cs))
	fmt.Fprintf(&b, "- action: %s\n- actor: %s\n- at: %s\n", cs.Action, actorLabel(cs.Actor), cs.CreatedAt.UTC().Format(data.TimeFormat))
	if cs.UndoOf > 0 {
		fmt.Fprintf(&b, "- undo of: #%d\n", cs.UndoOf)
	}
	if len(cs.Changes) > 0 {
		b.WriteString("\n### Changes\n\n")
		for _, ch := range cs.Changes {
			fmt.Fprintf(&b, "- %s\n", changeLine(ch))
		}
	}
	if len(cs.Conflicts) > 0 {
		b.WriteString("\n### Conflicts\n\n")
		for _, c := range cs.Conflicts {
			fmt.Fprintf(&b, "- %s: %s\n", c.Kind, c.Message)
		}
	}
	return b.String(), nil
}

// keptConflicts returns the kept conflicts of a change set.
func keptConflicts(cs *data.ChangeSet) []data.Conflict {
	if cs == nil {
		return nil
	}
	var out []data.Conflict
	for _, c := range cs.Conflicts {
		if c.Kind == data.ConflictKept {
			out = append(out, c)
		}
	}
	return out
}
