package app

import (
	"slices"

	"ofam.dev/matomeru/data"
)

// SetUndoPerCommand: one u takes back everything one command wrote (a verb
// run over a list's members, a composed verb's steps), not only its last
// change set. Off gives back one change set per u.
const SetUndoPerCommand = "undo.perCommand"

// undoSpans groups the change sets one command wrote, so contextual undo
// and redo take them back and forth together. Each change set number maps
// to the whole span, oldest first; a span of one is not kept.
type undoSpans map[int64][]int64

// note records nums (written by one command) as one span. An inner command
// (a composed verb's step) notes its own span first; the outer command's
// span holds it and replaces it.
func (sp undoSpans) note(nums []int64) {
	if len(nums) < 2 {
		return
	}
	span := slices.Clone(nums)
	slices.Sort(span)
	for _, n := range span {
		sp[n] = span
	}
}

func (a *App) undoPerCommand() bool {
	return a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetUndoPerCommand, true)
}

func (a *App) undoSpansOrInit() undoSpans {
	uc := a.undoCtrlOrInit()
	if uc.spans == nil {
		uc.spans = undoSpans{}
	}
	return uc.spans
}

// noteCommandSpan records the user change sets one command wrote as one
// span (recordCommandUndoOrigins).
func (a *App) noteCommandSpan(added []data.ChangeSet) {
	var nums []int64
	for _, cs := range added {
		if isUserEditChangeSet(cs) {
			nums = append(nums, cs.Number)
		}
	}
	a.undoSpansOrInit().note(nums)
}

// undoSpanOf is the change sets u (or ctrl+r) takes back with n, newest
// first: n's span with undo.perCommand on, else n alone. pending reports
// whether a member still needs it (not undone yet, or not redone yet).
func (a *App) undoSpanOf(n int64, pending func(int64) bool) []int64 {
	span := []int64{n}
	if a.undoPerCommand() {
		if got := a.undoSpansOrInit()[n]; len(got) > 1 {
			span = slices.Clone(got)
		}
	}
	span = slices.DeleteFunc(span, func(m int64) bool { return m != n && !pending(m) })
	slices.Reverse(span)
	return span
}

// undoSpan undoes or redoes (do) every change set of n's span, newest
// first, and notes what it wrote as one span, so the opposite key takes it
// all back too. It returns the last change set written, for finishUndo.
func (a *App) undoSpan(n int64, pending func(int64) bool, do func(int64) (data.UndoResult, error), origin UndoOrigin) (*data.ChangeSet, int, error) {
	var last *data.ChangeSet
	var made []int64
	for _, num := range a.undoSpanOf(n, pending) {
		res, err := do(num)
		if err != nil {
			a.undoSpansOrInit().note(made)
			return last, len(made), err
		}
		if res.ChangeSet != nil {
			last = res.ChangeSet
			made = append(made, res.ChangeSet.Number)
			a.undoCtrlOrInit().redoOrigins[res.ChangeSet.Number] = origin
		}
	}
	a.undoSpansOrInit().note(made)
	return last, len(made), nil
}

// sayUndoSpan adds to the undo status line how many change sets one key
// took back when it took back more than one.
func (a *App) sayUndoSpan(n int) {
	if n > 1 {
		a.say("%s · %d changes", a.status, n)
	}
}
