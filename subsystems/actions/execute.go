package actions

import (
	"fmt"
	"maps"
	"reflect"
	"strconv"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

// Execute runs a Ready evaluation's command: a statically registered verb
// expands into its composedOf steps, anything else runs as one atomic step.
// An evaluation that is not Ready yields a completed run with no steps.
func (e *Engine) Execute(eval values.Evaluation) values.ActionRun {
	cmd, ok := eval.Command()
	rs := values.NewRunState(eval.Screen(), values.Map{"$subject": subjectOf(eval.Chain(), cmd)})
	if !ok {
		return values.NewActionRun(rs, true, nil)
	}
	return e.run(rs, e.expand(cmd), eval.Chain())
}

// Cancel clears any pending chord on the run's Screen and marks it cancelled.
func (e *Engine) Cancel(run values.ActionRun) values.ActionRun {
	st := run.State()
	st = st.WithScreen(st.Screen().WithChord(st.Screen().Chord().Clear()))
	return values.NewActionRun(st, run.Completed(), nil).MarkCancelled()
}

// subjectOf is the selected record on the walked chain, else the command owner.
func subjectOf(chain values.ResponderChain, cmd values.Command) any {
	if s, ok := cmd.Args["subject"]; ok {
		return s
	}
	for _, obj := range chain.Path() {
		if rec, ok := obj.(values.Record); ok {
			return rec
		}
	}
	if cmd.Owner.IsZero() {
		return nil
	}
	return cmd.Owner
}

func (e *Engine) expand(cmd values.Command) []values.StepSpec {
	args := make(values.Args, len(cmd.Args)+1)
	maps.Copy(args, cmd.Args)
	if _, set := args["count"]; !set && cmd.Count > 0 {
		args["count"] = cmd.Count
	}
	if vs, ok := e.open().Verb(cmd.Verb); ok {
		return vs.Expand(args)
	}
	return []values.StepSpec{{Verb: cmd.Verb, Args: args}}
}

// run threads rs across steps; a step that emits an "async" Effect pauses the
// run until Resume delivers its EffectResultEvent.
func (e *Engine) run(rs values.RunState, steps []values.StepSpec, chain values.ResponderChain) values.ActionRun {
	for i, step := range steps {
		before := len(rs.Effects())
		rs = e.runStep(rs, step, chain)
		if rs.Err() != nil {
			return values.NewActionRun(rs, true, nil)
		}
		if awaitsAsync(rs.Effects()[before:]) {
			rest := steps[i+1:]
			return values.NewActionRun(rs, false, func(st values.RunState, ev values.EffectResultEvent) values.ActionRun {
				if ev.Err != nil {
					return values.NewActionRun(st.Fail(ev.Err), true, nil)
				}
				return e.run(st.WithValue(ev.Slot, ev.Value), rest, chain)
			})
		}
	}
	return values.NewActionRun(rs, true, nil)
}

func awaitsAsync(fx []values.Effect) bool {
	for _, f := range fx {
		if f.Kind == "async" {
			return true
		}
	}
	return false
}

func (e *Engine) runStep(rs values.RunState, step values.StepSpec, chain values.ResponderChain) values.RunState {
	pass, err := evalWhen(step.When, rs.Values())
	if err != nil {
		return rs.WithStep(values.StepTrace{Verb: step.Verb, Err: err.Error()}).Fail(err)
	}
	if !pass {
		return rs.WithStep(values.StepTrace{Verb: step.Verb, Skipped: true})
	}
	apply, owner, ok := e.handler(step.Verb, chain)
	if !ok {
		err := fmt.Errorf("actions: no live capability or global step for %q", step.Verb)
		return rs.WithStep(values.StepTrace{Verb: step.Verb, Err: err.Error()}).Fail(err)
	}
	next := apply(rs, resolveArgs(step.Args, rs.Values()))
	tr := values.StepTrace{Verb: step.Verb, Owner: owner}
	if next.Err() != nil {
		tr.Err = next.Err().Error()
		return next.WithStep(tr)
	}
	next = next.WithStep(tr)
	if step.As != "" {
		prev, _ := next.Value("$prev")
		next = next.WithValue(step.As, prev)
	}
	return next
}

// handler finds the live capability on the walked chain, else a global step.
func (e *Engine) handler(verb string, chain values.ResponderChain) (StepFunc, values.Ref, bool) {
	if c, ok := chain.Lookup(verb); ok && c.Apply != nil {
		return c.Apply, c.Owner, true
	}
	if g, ok := e.globals[verb]; ok && g != nil {
		return g, values.Ref{}, true
	}
	return nil, values.Ref{}, false
}

func resolveArgs(args values.Args, vals values.Map) values.Args {
	out := make(values.Args, len(args))
	for k, v := range args {
		out[k] = resolveValue(v, vals)
	}
	return out
}

func isReference(s string) bool {
	return s == "$subject" || s == "$prev" || strings.HasPrefix(s, "$step.") ||
		strings.HasPrefix(s, "$subject.") || strings.HasPrefix(s, "$prev.")
}

// resolveValue replaces "$subject", "$prev", "$step.<name>" and their
// ".first" / ".len" accessors with values from earlier steps.
func resolveValue(v any, vals values.Map) any {
	s, ok := v.(string)
	if !ok || !isReference(s) {
		return v
	}
	if val, found := vals[s]; found {
		return val
	}
	base, accessor, cut := cutLast(s, ".")
	if !cut {
		return nil
	}
	switch accessor {
	case "first":
		return firstOf(vals[base])
	case "len":
		return lenOf(vals[base])
	}
	return nil
}

func cutLast(s, sep string) (string, string, bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

func firstOf(v any) any {
	if set, ok := v.(values.RecordSet); ok {
		if rec, has := set.First(); has {
			return rec
		}
		return nil
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		if rv.Len() == 0 {
			return nil
		}
		return rv.Index(0).Interface()
	}
	return v
}

func lenOf(v any) int {
	if v == nil {
		return 0
	}
	if set, ok := v.(values.RecordSet); ok {
		return set.Len()
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map, reflect.String:
		return rv.Len()
	}
	return 1
}

// evalWhen evaluates a step guard: "", "<ref>", or "<ref> <op> <literal>"
// where op is ==, !=, >, <, >=, <= and literal is nil, true, false, an
// integer, a reference, or a bare word.
func evalWhen(expr string, vals values.Map) (bool, error) {
	fields := strings.Fields(expr)
	switch len(fields) {
	case 0:
		return true, nil
	case 1:
		return truthy(resolveValue(fields[0], vals)), nil
	case 3:
		return compare(fields[1], resolveValue(fields[0], vals), literal(fields[2], vals))
	}
	return false, fmt.Errorf("actions: cannot parse when guard %q", expr)
}

func truthy(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return !isNil(v)
}

func literal(s string, vals values.Map) any {
	switch s {
	case "nil":
		return nil
	case "true":
		return true
	case "false":
		return false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return resolveValue(s, vals)
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface, reflect.Func:
		return rv.IsNil()
	}
	return false
}

func compare(op string, lhs, rhs any) (bool, error) {
	if isNil(lhs) || isNil(rhs) {
		return compareEquality(op, isNil(lhs) == isNil(rhs))
	}
	if r, ok := rhs.(int); ok {
		if l, lok := toInt(lhs); lok {
			return compareInts(op, l, r)
		}
	}
	return compareEquality(op, fmt.Sprint(lhs) == fmt.Sprint(rhs))
}

func compareEquality(op string, equal bool) (bool, error) {
	switch op {
	case "==":
		return equal, nil
	case "!=":
		return !equal, nil
	}
	return false, fmt.Errorf("actions: operator %q needs numbers", op)
}

func compareInts(op string, l, r int) (bool, error) {
	switch op {
	case "==":
		return l == r, nil
	case "!=":
		return l != r, nil
	case ">":
		return l > r, nil
	case "<":
		return l < r, nil
	case ">=":
		return l >= r, nil
	case "<=":
		return l <= r, nil
	}
	return false, fmt.Errorf("actions: unknown operator %q", op)
}

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	}
	return 0, false
}
