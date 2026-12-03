package app

import (
	"slices"
	"strconv"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// CmdRecordRelationMove moves one stored relation among its siblings (the
// relations of the same kind from the same record): data.Store.MoveRelation.
// Its from, relation and to arguments name the relation; without them it
// moves the relation the focused relation section row stands for (the row's
// relationFrom, relationName and relationTo facts). where is up, down, top or
// bottom; position (1-based) moves to a place when where is empty. Every
// noun and every relation kind takes the same path.
const CmdRecordRelationMove = "record.relation.move"

// CmdRecordRelationToggle relates or unrelates two records by one relation
// kind (from -relation-> to): state on relates, off unrelates, toggle (the
// default) flips. A new relation goes last among its siblings. Its ends and
// kind default to the focused relation section row's facts, like move's.
// CmdRecordRelationClear unrelates every relation of one kind from a record
// in one change set. Both take every noun and relation kind the same way;
// composed verbs in defaults/verbs give them friendly names
// (pane.cycle.toggle, project.cycle.clear, ...).
const (
	CmdRecordRelationToggle = "record.relation.toggle"
	CmdRecordRelationClear  = "record.relation.clear"
)

// Relation toggle states (the state argument of record.relation.toggle; any
// other value, toggle among them, flips).
const (
	relationStateOn  = "on"
	relationStateOff = "off"
)

func (a *App) registerRelationOrder() {
	a.handle(CmdRecordRelationMove, a.recordRelationMove)
	a.handle(CmdRecordRelationToggle, a.recordRelationToggle)
	a.handle(CmdRecordRelationClear, a.recordRelationClear)
}

// recordRelationToggle relates or unrelates from -relation-> to by its state
// argument. Relating twice or unrelating what is not there changes nothing
// and says so.
func (a *App) recordRelationToggle(s core.State, c core.Command) core.StepResult {
	in, ok := a.relationMoveInput(s, c)
	if !ok {
		a.say("%s: nothing to relate here · pass from, relation and to", c.ID)
		return core.Next(s)
	}
	siblings, err := a.Store.Related(in.From, in.Kind, data.Outgoing)
	if err != nil {
		a.fail("relation", err)
		return core.Next(s)
	}
	at := slices.IndexFunc(siblings, func(rel data.Relation) bool { return rel.From == in.From && rel.To == in.To })
	on := relationWanted(c.Arg("state"), at >= 0)
	title, owner := a.title(in.To), a.title(in.From)
	switch {
	case on && at >= 0:
		a.say("%s: %s is already in %s's list (%d of %d)", in.Kind, title, owner, at+1, len(siblings))
	case on:
		if _, _, err := a.Store.Relate(data.RelateInput{From: in.From, Kind: in.Kind, To: in.To}, lineageActor(c)); err != nil {
			a.fail("relate", err)
			return core.Next(s)
		}
		a.say("%s: added %s to %s's list (%d of %d) · u undoes", in.Kind, title, owner, len(siblings)+1, len(siblings)+1)
	case at < 0:
		a.say("%s: %s is not in %s's list", in.Kind, title, owner)
	default:
		if _, err := a.Store.Unrelate(in.From, in.Kind, in.To, lineageActor(c)); err != nil {
			a.fail("unrelate", err)
			return core.Next(s)
		}
		a.say("%s: removed %s from %s's list · u undoes", in.Kind, title, owner)
	}
	a.viewMemo.gen++
	return core.Next(s)
}

// relationWanted reports whether a relation should exist after a toggle with
// state (on, off, toggle; empty is toggle) when it exists now or not.
func relationWanted(state string, present bool) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case relationStateOn:
		return true
	case relationStateOff:
		return false
	}
	return !present
}

// recordRelationClear unrelates every relation of one kind from a record:
// the from and relation arguments, else the focused relation row's facts.
func (a *App) recordRelationClear(s core.State, c core.Command) core.StepResult {
	var facts map[string]any
	root := a.View(s)
	if n := root.Find(s.ActiveFrame().FocusID); n != nil {
		facts = n.Facts
	}
	from, okFrom := relationEndArg(c.Args["from"], facts["relationFrom"])
	kind := strings.TrimSpace(data.Text(c.Args["relation"]))
	if kind == "" {
		kind = strings.TrimSpace(data.Text(facts["relationName"]))
	}
	if !okFrom || kind == "" {
		a.say("%s: nothing to clear here · pass from and relation", c.ID)
		return core.Next(s)
	}
	n, _, err := a.Store.ClearRelations(from, kind, lineageActor(c))
	if err != nil {
		a.fail("clear relations", err)
		return core.Next(s)
	}
	a.viewMemo.gen++
	if n == 0 {
		a.say("%s: %s's list is already empty", kind, a.title(from))
		return core.Next(s)
	}
	a.say("%s: removed %d from %s's list · u undoes", kind, n, a.title(from))
	return core.Next(s)
}

// recordRelationMove moves the relation and keeps the focus on its row: the
// row's ID names the related record, not its place, so the redrawn section
// holds the same focus ID at the new place.
func (a *App) recordRelationMove(s core.State, c core.Command) core.StepResult {
	in, ok := a.relationMoveInput(s, c)
	if !ok {
		a.say("no relation to move here · focus a row of a relation section")
		return core.Next(s)
	}
	res, err := a.Store.MoveRelation(in, lineageActor(c))
	if err != nil {
		a.fail("move relation", err)
		return core.Next(s)
	}
	a.viewMemo.gen++
	switch {
	case res.Moved:
		a.say("%s moved to %d of %d · u undoes", in.Kind, res.To, res.Count)
	case res.To == 1:
		a.say("%s: already first of %d", in.Kind, res.Count)
	case res.To == res.Count:
		a.say("%s: already last of %d", in.Kind, res.Count)
	default:
		a.say("%s: already at %d of %d", in.Kind, res.To, res.Count)
	}
	return core.Next(s)
}

// relationMoveInput reads the relation and the place from the arguments,
// falling back to the facts of the focused row for each end and the kind.
func (a *App) relationMoveInput(s core.State, c core.Command) (data.MoveRelationInput, bool) {
	var facts map[string]any
	root := a.View(s)
	if n := root.Find(s.ActiveFrame().FocusID); n != nil {
		facts = n.Facts
	}
	from, okFrom := relationEndArg(c.Args["from"], facts["relationFrom"])
	to, okTo := relationEndArg(c.Args["to"], facts["relationTo"])
	kind := strings.TrimSpace(data.Text(c.Args["relation"]))
	if kind == "" {
		kind = strings.TrimSpace(data.Text(facts["relationName"]))
	}
	position, _ := strconv.Atoi(strings.TrimSpace(data.Text(c.Args["position"])))
	in := data.MoveRelationInput{From: from, Kind: kind, To: to, Where: strings.TrimSpace(c.Arg("where")), Position: position}
	return in, okFrom && okTo && kind != ""
}

// relationEndArg reads one end of a relation: the argument as a ref
// ({kind, id}, core.Ref or "kind:id"), else the fact's "kind:id".
func relationEndArg(arg, fact any) (core.Ref, bool) {
	for _, v := range []any{arg, fact} {
		if ref, ok := data.AsRef(v); ok {
			return ref, true
		}
		if kind, id, ok := strings.Cut(strings.TrimSpace(data.Text(v)), ":"); ok && kind != "" && id != "" {
			return core.Ref{Kind: kind, ID: id}, true
		}
	}
	return core.Ref{}, false
}
