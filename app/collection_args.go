package app

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The over argument: every verb takes it, as every verb takes a count. Its
// value names the records the verb runs on, once each: a collection (a
// list, or any record whose noun declares data.CollectionSpec), whose
// members it runs on; a ref or several ("kind:id", {kind, id}, a list of
// them); or "$selection", the records the command would act on now (the
// visual range, else the marked rows, else the focused record). overDepth
// opens nested collections (data.Store.Members: 1, the default, is the
// direct members, 0 every level); without it the setting
// collections.over.depth decides.
const (
	argOver                 = "over"
	argOverDepth            = "overDepth"
	overSelection           = "$selection"
	SetCollectionsOverDepth = "collections.over.depth"
)

// overSourcePrefix starts the Source of each member's command, so the
// handler takes the member as its target (subject, targetRefs) the way it
// takes a CLI or MCP target.
const overSourcePrefix = "over:"

// withOverArg is fn, or, when c carries an over argument, fn run once per
// record it names (runOver). The command keeps its over argument until it
// runs, so a form asking for its missing args runs it over the same records.
func (a *App) withOverArg(c core.Command, fn core.Handler) core.Handler {
	if _, has := c.Args[argOver]; !has {
		return fn
	}
	return func(s core.State, c core.Command) core.StepResult { return a.runOver(s, c, fn) }
}

// overMember is how one member's run ended: the status line it left, and
// whether it failed (the handler reported an error).
type overMember struct {
	ref    core.Ref
	status string
	failed bool
}

// runOver runs fn once per member of c's over argument, in order, each
// with the member as its target and without the over argument. Every run
// happens inside the one command, so its change sets are one undo step
// (recordCommandUndoOrigins groups them) and one action-log entry. The
// status line says how many members ran and names the ones that failed.
func (a *App) runOver(s core.State, c core.Command, fn core.Handler) core.StepResult {
	src := overSourceText(c.Args[argOver])
	members, err := a.overMembers(s, c)
	if err != nil {
		a.fail(c.ID+" over "+src, err)
		return core.Next(s)
	}
	if len(members) == 0 {
		a.say("%s over %s: no members to run on", c.ID, src)
		return core.Next(s)
	}
	args := maps.Clone(c.Args)
	delete(args, argOver)
	delete(args, argOverDepth)
	var effects []core.Effect
	results := make([]overMember, 0, len(members))
	for _, ref := range members {
		mc := c
		mc.Args = maps.Clone(args)
		mc.Target = &ref
		mc.Targets = []core.Ref{ref}
		mc.Source = overSourcePrefix + src
		res, out := a.runOverMember(s, mc, fn)
		s = out.State
		effects = append(effects, out.Effects...)
		results = append(results, res)
	}
	a.say("%s", overSummary(c.ID, src, results))
	return core.StepResult{State: s, Effects: effects}
}

// runOverMember runs fn for one member, noting whether it failed; a failure
// still fails the whole command's action-log entry.
func (a *App) runOverMember(s core.State, c core.Command, fn core.Handler) (overMember, core.StepResult) {
	prev := a.actionResult
	mine := &actionLogResult{}
	a.actionResult = mine
	a.status = ""
	out := fn(s, c)
	a.actionResult = prev
	if prev != nil && mine.failure != "" {
		prev.failure = mine.failure
	}
	res := overMember{ref: *c.Target, status: a.status, failed: mine.failure != ""}
	if res.failed {
		res.status = a.title(res.ref) + ": " + res.status
	}
	return res, out
}

// overSummary is the one status line of a run over members: how many ran,
// the failures by title with their reason, and the last member's own line
// when there was one member.
func overSummary(verb, src string, results []overMember) string {
	var failed []string
	for _, r := range results {
		if r.failed {
			failed = append(failed, r.status)
		}
	}
	done := len(results) - len(failed)
	line := fmt.Sprintf("%s over %s: %d of %d members", verb, src, done, len(results))
	if len(failed) > 0 {
		line += " · failed: " + strings.Join(failed, "; ")
	}
	if len(results) == 1 && results[0].status != "" && len(failed) == 0 {
		line += " · " + results[0].status
	}
	return line + " · u undoes"
}

// pinOverSelection replaces an over argument of "$selection" with the
// records the command would act on now (targetRefs), as a list of refs
// (run on as they are: a selected list is one record, not its members),
// before anything else reads the command: a form that asks for a missing
// argument opens over the page and would move the focus.
func (a *App) pinOverSelection(s core.State, c core.Command) core.Command {
	text, ok := c.Args[argOver].(string)
	if !ok || strings.TrimSpace(text) != overSelection {
		return c
	}
	probe := c
	probe.Args = maps.Clone(c.Args)
	delete(probe.Args, argOver)
	refs, _ := a.targetRefs(s, probe)
	picked := make([]any, len(refs))
	for i, ref := range refs {
		picked[i] = data.RefText(ref)
	}
	c.Args = maps.Clone(c.Args)
	c.Args[argOver] = picked
	return c
}

// overMembers resolves c's over argument to the records to run on.
func (a *App) overMembers(_ core.State, c core.Command) ([]core.Ref, error) {
	return a.Store.OverRefs(c.Args[argOver], a.overDepth(c))
}

// overDepth is the overDepth argument, else the collections.over.depth
// setting (default 1: direct members).
func (a *App) overDepth(c core.Command) int {
	if v, ok := c.Args[argOverDepth]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(data.Text(v))); err == nil {
			return n
		}
	}
	if a.cfg == nil || a.cfg.Settings == nil {
		return 1
	}
	return a.cfg.Settings.Int(SetCollectionsOverDepth, 1)
}

// overSourceText names the over argument in status lines and as the
// members' command source.
func overSourceText(v any) string {
	if ref, ok := data.AsRef(v); ok {
		return data.RefText(ref)
	}
	if refs, err := data.ParseRefs(v); err == nil && len(refs) > 0 {
		parts := make([]string, len(refs))
		for i, ref := range refs {
			parts[i] = data.RefText(ref)
		}
		return strings.Join(parts, ",")
	}
	return strings.TrimSpace(data.Text(v))
}
