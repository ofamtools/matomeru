package app

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/input"
)

// actionLogResult observes the current synchronous handler. Nested dispatches
// own their own results.
type actionLogResult struct {
	failure string
}

func (a *App) newActionLog() *data.ActionLogStore {
	dbPath := a.Store.DBPath()
	if dbPath == "" || dbPath == ":memory:" || strings.Contains(dbPath, "mode=memory") {
		return data.NewActionLogStore("")
	}
	if path, ok := strings.CutPrefix(dbPath, "file:"); ok {
		dbPath, _, _ = strings.Cut(path, "?")
		if dbPath == "" || dbPath == ":memory:" {
			return data.NewActionLogStore("")
		}
	}
	dir := a.opts.DataDir
	if dir == "" {
		dir = filepath.Dir(dbPath)
	}
	return data.NewActionLogStore(filepath.Join(dir, "action-log.jsonl"))
}

// actionDispatch is what the handler wrapper read before the command ran.
type actionDispatch struct {
	mode, modal string
}

// executeAction runs fn and returns the log entry for the command, nil when
// the command is not logged. The wrapper records the entry once the command
// settled (recordActionLog), so the entry can name the change sets it wrote.
func (a *App) executeAction(s core.State, c core.Command, fn core.Handler, d actionDispatch) (core.StepResult, *data.ActionLogEntry) {
	previous := a.actionResult
	a.actionResult = &actionLogResult{} // a failure reaches the caller even when nothing is logged
	defer a.restoreActionResult(previous)

	if !a.actionLogEnabled() || noisyAction(c.ID) {
		return fn(s, c), nil
	}
	spec, _ := a.bind.Keymap.Commands.Lookup(c.ID)
	if enabled, ok := spec.Meta["actionLog"].(bool); ok && !enabled {
		return fn(s, c), nil
	}

	entry := data.ActionLogEntry{
		At: a.now(), Command: c.ID, Target: s.ActiveFrame().FocusID,
		Space: s.ActivePage, Source: c.Source, Outcome: "ok", Detail: spec.Description,
	}
	if ref, ok := a.subject(s, c); ok {
		entry.Target = data.RefText(ref)
	}
	if entry.Source == "" {
		entry.Source = "app"
	}
	if a.actionLogDispatchFields() {
		copyDispatchFields(&entry, spec, c, d)
	}

	result := &actionLogResult{}
	a.actionResult = result
	out := fn(s, c)
	if result.failure != "" {
		entry.Outcome = "error"
		if entry.Detail == "" {
			entry.Detail = result.failure
		} else {
			entry.Detail += ": " + result.failure
		}
	}
	return out, &entry
}

// restoreActionResult gives the command that ran this one its result back.
// A command run inside another (a composed verb's step) that failed fails
// the command that ran it too.
func (a *App) restoreActionResult(previous *actionLogResult) {
	if inner := a.actionResult; previous != nil && inner != nil && inner.failure != "" && previous.failure == "" {
		previous.failure = inner.failure
	}
	a.actionResult = previous
}

// copyDispatchFields copies the mode, modal, arguments, count, targets and
// actor the dispatch already holds. A param typed "secret" is masked.
func copyDispatchFields(entry *data.ActionLogEntry, spec core.CommandSpec, c core.Command, d actionDispatch) {
	entry.Mode, entry.Modal, entry.Count = d.mode, d.modal, c.Count
	if len(c.Args) > 0 {
		entry.Args = maps.Clone(c.Args)
		for _, p := range spec.Params {
			if _, ok := entry.Args[p.Name]; ok && p.Type == paramSecret {
				entry.Args[p.Name] = "<secret>"
			}
		}
	}
	for _, ref := range c.Targets {
		entry.Targets = append(entry.Targets, data.RefText(ref))
	}
	if c.Actor.Kind != "" || c.Actor.ID != "" {
		entry.Actor = strings.Trim(c.Actor.Kind+":"+c.Actor.ID, ":")
	}
}

// paramSecret is the param type whose values the log masks.
const paramSecret core.ParamType = "secret"

// recordActionLog writes entry (before the view is rebuilt, so the log in
// view shows it), adding the change sets the command wrote since beforeRev.
// It returns the entry's ID, or "" when nothing was recorded.
func (a *App) recordActionLog(entry *data.ActionLogEntry, beforeRev int64) string {
	if entry != nil && a.Store != nil {
		_ = a.Store.TallyActionRun(entry.Command, entry.At) // the verb's run tally (verb_usage.go)
	}
	if entry == nil || a.actionLog == nil {
		return ""
	}
	if a.actionLogDispatchFields() && a.Store != nil {
		if after, err := a.Store.LatestChangeSetNumber(); err == nil && after > beforeRev {
			if added, err := a.Store.ChangeSetsSince(beforeRev); err == nil {
				for _, cs := range added {
					if isUserEditChangeSet(cs) {
						entry.ChangeSets = append(entry.ChangeSets, cs.Number)
					}
				}
			}
		}
	}
	return a.actionLog.Record(*entry)
}

// amendActionLogContext adds the context contextual undo captured for the
// entry's first change set, once the command settled.
func (a *App) amendActionLogContext(id string, entry *data.ActionLogEntry) {
	if id == "" || entry == nil || len(entry.ChangeSets) == 0 {
		return
	}
	if orig, ok := a.UndoOrigin(entry.ChangeSets[0]); ok {
		ctx := actionContextOf(orig)
		a.actionLog.Amend(id, func(e *data.ActionLogEntry) { e.Context = ctx })
	}
}

func actionContextOf(o UndoOrigin) *data.ActionContext {
	return &data.ActionContext{
		SpaceLabel: o.SpaceLabel, Region: o.Region, ContextChain: slices.Clone(o.ContextChain),
		ShowRef: o.ShowRef, ProjectKey: o.ProjectKey, Subjects: slices.Clone(o.Subjects),
	}
}

func (a *App) actionLogDispatchFields() bool {
	return a.cfg.Settings.Bool(SetActionLogDispatchFields, true)
}

func (a *App) actionLogEnabled() bool {
	return a.actionLog != nil && a.cfg.Settings.Bool(SetActionLogEnabled, true)
}

func noisyAction(id string) bool {
	return id == "" || id == CmdTermInput || id == CmdProjectNavToggle || id == CmdProjectSectionSelect ||
		input.IsReadlineCommand(id) ||
		strings.HasPrefix(id, "motion.") || strings.HasPrefix(id, "focus.") ||
		strings.HasSuffix(id, ".insert") || strings.HasSuffix(id, ".backspace")
}

// The status line can interpolate input and details returned by subprocesses.
// Persist the operation and known cause instead of copying those values.
func (a *App) observeActionFailure(err error) {
	if a.actionResult == nil {
		return
	}
	switch {
	case errors.Is(err, data.ErrNotFound):
		a.actionResult.failure = "record not found"
	default:
		a.actionResult.failure = "handler failed"
	}
}
