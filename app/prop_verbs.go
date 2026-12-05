package app

import (
	"fmt"
	"strconv"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/form"
)

// The generic property verbs: each takes the property as its prop arg (and
// a value, values or dir) and reads everything else from the record's
// schema (data.Store.PropNext), so a verb written for one property runs on
// any property of any noun, universal ones included, by passing args: from
// a binding row, the palette, a composed verb's step, an actions.json
// action, the CLI (mtm <noun> prop ...) and MCP (data.prop.*). The named
// property verbs (record.star, task.priority.cycle, record.status.cycle,
// record.field.toggle, ...) are composed rows over these
// (defaults/verbs/records.json), so injecting prop into any of them runs it
// on another property. An empty prop is each record's primary status;
// "$facts.field" is the property under the cursor.
const (
	CmdRecordPropSet    = "record.prop.set"
	CmdRecordPropToggle = "record.prop.toggle"
	CmdRecordPropCycle  = "record.prop.cycle"
	CmdRecordPropPick   = "record.prop.pick"
)

// propVerbHandlers is the generic property verbs' handlers by verb.
func (a *App) propVerbHandlers() map[string]func(core.State, core.Command) core.StepResult {
	return map[string]func(core.State, core.Command) core.StepResult{
		CmdRecordPropSet:    a.propVerb(data.PropSet),
		CmdRecordPropToggle: a.propVerb(data.PropToggle),
		CmdRecordPropCycle:  a.propVerb(data.PropCycle),
		CmdRecordPropPick:   a.propPick,
	}
}

// propVerb runs one generic property operation on the records the command
// acts on (targetRefs: the selection, else the focused record).
func (a *App) propVerb(op string) func(core.State, core.Command) core.StepResult {
	return func(s core.State, c core.Command) core.StepResult {
		refs, fromSel := a.targetRefs(s, c)
		if len(refs) == 0 {
			a.say("%s: no record here", c.ID)
			return core.Next(s)
		}
		if fromSel {
			a.clearActiveVisual(s)
		}
		return a.runPropOp(s, c.ID, refs, data.PropOp{
			Op: op, Prop: strings.TrimSpace(c.Arg("prop")), Value: c.Args["value"],
			Values: listArg(c.Args["values"]), Dir: dirArg(c.Args["dir"]),
		})
	}
}

// runPropOp writes op on refs in one change set and says what changed.
func (a *App) runPropOp(s core.State, verb string, refs []core.Ref, op data.PropOp) core.StepResult {
	op.Action = verb
	cs, changes, err := a.Store.ApplyPropOp(refs, op, User)
	if err != nil {
		a.fail(verb, err)
		return core.Next(s)
	}
	for _, ch := range changes {
		a.followRecord(ch.From, ch.Ref)
	}
	a.viewMemo.gen++
	what := fmt.Sprintf("%s %s on %d %s", op.Op, changes[0].Prop, len(changes), a.batchNoun(refs))
	if len(changes) == 1 {
		what = fmt.Sprintf("%s · %s → %s", a.title(changes[0].Ref), changes[0].Prop, data.PropLabel(changes[0].New))
	}
	a.wrote(what, cs, nil)
	return core.Next(s)
}

// propPick opens the one editor for a property's type (enum picker, ref
// picker, toggle, inline text) on the property prop names, or on the
// focused row without one (record.field.edit). A text property that is not
// the focused row opens in the edit form, focused on it.
func (a *App) propPick(s core.State, c core.Command) core.StepResult {
	prop := strings.TrimSpace(c.Arg("prop"))
	if focused, ok := a.focusedFieldTarget(s); prop == "" || (ok && focused.field == prop) {
		return a.recordFieldEdit(s, c)
	}
	ref, ok := a.subject(s, c)
	if !ok {
		a.say("%s: no record here", c.ID)
		return core.Next(s)
	}
	t := fieldTarget{ref: ref, field: prop, row: prop, spec: a.Store.Registry().PropertySpec(ref.Kind, prop)}
	if rec, err := a.Store.GetCurrent(ref); err == nil && rec != nil {
		t.value = a.Store.PropertyValue(*rec, prop)
	}
	kind := form.KindFor(t.spec.ParamSpec())
	if _, isRef := data.AsRef(t.value); isRef || len(t.spec.RefKinds) > 0 {
		kind = form.KindRef
	}
	if t.spec.Style != nil && t.spec.Style.On != "" {
		kind = form.KindBool
	}
	if edit, ok := fieldEditors[kind]; ok {
		return edit(a, s, t)
	}
	return a.edit(s, core.Command{ID: c.ID, Target: &ref, Args: map[string]any{"field": prop, "start": true}, Source: c.Source})
}

// listArg reads a list arg: a JSON list, or text split at commas.
func listArg(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	case string:
		var out []any
		for _, part := range strings.Split(x, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	return nil
}

// dirArg is a cycle direction arg: -1 (or "prev") steps back.
func dirArg(v any) int {
	if s, ok := v.(string); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return n
		}
		if strings.HasPrefix(strings.TrimSpace(s), "prev") {
			return -1
		}
	}
	return intArg(v)
}
