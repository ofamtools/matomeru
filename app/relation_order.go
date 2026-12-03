package app

import (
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

func (a *App) registerRelationOrder() {
	a.handle(CmdRecordRelationMove, a.recordRelationMove)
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
