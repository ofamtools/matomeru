package actions

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/matomeru/subsystems/capabilities"
	"ofam.dev/matomeru/subsystems/values"
)

// Execute runs a Ready evaluation's command: a statically registered verb
// expands into its composedOf steps, anything else runs as one atomic step.
// An evaluation that is not Ready yields a completed run with no steps.
func (e *engine) Execute(eval values.Evaluation) values.ActionRun {
	cmd, ok := eval.Command()
	rs := values.NewRunState(eval.Screen(), nil)
	if !ok {
		return complete(rs)
	}
	return e.execute(rs, cmd, eval.Chain(), nil, complete)
}

type continuation func(values.RunState) values.ActionRun

func complete(rs values.RunState) values.ActionRun {
	return values.NewActionRun(rs, true, nil)
}

type invocation struct {
	command values.Command
	route   string
}

func (e *engine) execute(rs values.RunState, cmd values.Command, chain values.ResponderChain, stack []invocation, after continuation) values.ActionRun {
	route := rs.Screen().ActiveRoute().Key()
	for _, active := range stack {
		if active.route == route && reflect.DeepEqual(active.command, cmd) {
			return complete(rs.Fail(fmt.Errorf("actions: recursive invocation of %q on %s", cmd.Verb, route)))
		}
	}
	stack = append(slices.Clone(stack), invocation{command: cmd, route: route})
	steps := e.expand(cmd)
	var owner values.Ref
	if len(steps) == 1 && steps[0].Verb == cmd.Verb {
		owner = cmd.Owner
	}
	return newStepRunner(e, chain, stack, after).Run(rs.WithSubject(subjectOf(chain, cmd)), steps, owner)
}

// Cancel clears any pending chord on the run's Screen and marks it cancelled.
func (e *engine) Cancel(run values.ActionRun) values.ActionRun {
	st := run.State()
	st = st.WithScreen(st.Screen().WithChord(st.Screen().Chord().Clear()))
	return values.NewActionRun(st, run.Completed(), nil).MarkCancelled()
}

// subjectOf is the selected record on the walked chain, else the command owner.
func subjectOf(chain values.ResponderChain, cmd values.Command) any {
	if s, ok := cmd.Args["subject"]; ok {
		return s
	}
	var focused values.Record
	for _, obj := range chain.Path() {
		if rec, ok := obj.(values.Record); ok {
			if rec.Ref() == cmd.Owner {
				return rec
			}
			if focused.Ref().IsZero() {
				focused = rec
			}
		}
	}
	if !focused.Ref().IsZero() {
		return focused
	}
	if cmd.Owner.IsZero() {
		return nil
	}
	return cmd.Owner
}

func (e *engine) expand(cmd values.Command) []values.StepSpec {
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

// StepRunner threads action state through a command's steps and continuations.
type StepRunner struct {
	engine *engine
	chain  values.ResponderChain
	stack  []invocation
	after  continuation
}

func newStepRunner(e *engine, chain values.ResponderChain, stack []invocation, after continuation) StepRunner {
	return StepRunner{engine: e, chain: chain, stack: stack, after: after}
}

// Run advances through the steps until they complete, fail or ask for an
// asynchronous result or nested invocation.
func (r StepRunner) Run(rs values.RunState, steps []values.StepSpec, owner values.Ref) values.ActionRun {
	for i, step := range steps {
		before := len(rs.Effects())
		rs = r.RunOne(rs, step, owner)
		if rs.Err() != nil {
			return complete(rs)
		}
		remaining := steps[i+1:]
		if awaitsAsync(rs.Effects()[before:]) {
			return r.PauseForAsync(rs, remaining)
		}
		if st, cmd, ok := rs.TakeInvocation(); ok {
			return r.invoke(st, cmd, remaining)
		}
	}
	return r.after(rs)
}

// PauseForAsync resumes the remaining steps after the result is available.
func (r StepRunner) PauseForAsync(rs values.RunState, remaining []values.StepSpec) values.ActionRun {
	return values.NewActionRun(rs, false, func(st values.RunState, ev values.EffectResultEvent) values.ActionRun {
		if ev.Err != nil {
			return complete(st.Fail(ev.Err))
		}
		return r.resume(st.WithValue(ev.Slot, ev.Value), remaining)
	})
}

func (r StepRunner) resume(rs values.RunState, remaining []values.StepSpec) values.ActionRun {
	if st, cmd, ok := rs.TakeInvocation(); ok {
		return r.invoke(st, cmd, remaining)
	}
	return r.Run(rs, remaining, values.Ref{})
}

func (r StepRunner) invoke(rs values.RunState, cmd values.Command, remaining []values.StepSpec) values.ActionRun {
	subject, _ := rs.Value("$subject")
	chain := r.engine.Chain(rs.Screen())
	return r.engine.execute(rs, cmd, chain, r.stack, func(st values.RunState) values.ActionRun {
		return r.Run(st.WithSubject(subject), remaining, values.Ref{})
	})
}

func awaitsAsync(fx []values.Effect) bool {
	for _, f := range fx {
		if f.Kind == "async" {
			return true
		}
	}
	return false
}

// RunOne guards, resolves and applies one step, then records its trace.
func (r StepRunner) RunOne(rs values.RunState, step values.StepSpec, target values.Ref) values.RunState {
	resolver := newRefResolver(rs.Values())
	pass, err := parseGuard(step.When).Eval(resolver)
	if err != nil {
		return failStep(rs, step.Verb, err)
	}
	if !pass {
		return rs.WithStep(values.StepTrace{Verb: step.Verb, Skipped: true})
	}
	apply, owner, ok := r.handler(step.Verb, target)
	if !ok {
		return failStep(rs, step.Verb, fmt.Errorf("actions: no live capability or global step for %q", step.Verb))
	}
	return finishStep(apply(rs, resolver.ResolveArgs(step.Args)), step, owner)
}

func failStep(rs values.RunState, verb string, err error) values.RunState {
	return rs.WithStep(values.StepTrace{Verb: verb, Err: err.Error()}).Fail(err)
}

func finishStep(next values.RunState, step values.StepSpec, owner values.Ref) values.RunState {
	trace := values.StepTrace{Verb: step.Verb, Owner: owner}
	if err := next.Err(); err != nil {
		trace.Err = err.Error()
		return next.WithStep(trace)
	}
	next = next.WithStep(trace)
	if step.As != "" {
		prev, _ := next.Value("$prev")
		next = next.WithValue(step.As, prev)
	}
	return next
}

// handler finds the live capability on the walked chain, else a global step.
func (r StepRunner) handler(verb string, target values.Ref) (StepFunc, values.Ref, bool) {
	c, ok := r.capability(verb, target)
	if ok && c.Apply != nil {
		return c.Apply, c.Owner, true
	}
	if g := r.engine.globalStep(verb); g != nil {
		return g, values.Ref{}, true
	}
	return nil, values.Ref{}, false
}

func (r StepRunner) capability(verb string, target values.Ref) (values.Capability, bool) {
	if target.IsZero() {
		// Implicit commands see the winner recorded when the chain was evaluated.
		return r.chain.Lookup(verb)
	}
	return capabilities.GetOwned(r.chain.Path(), verb, target)
}

func (e *engine) globalStep(verb string) StepFunc { return e.globals[verb] }

// RefResolver resolves the values visible to a step.
type RefResolver struct {
	values values.Map
}

func newRefResolver(vals values.Map) RefResolver { return RefResolver{values: vals} }

// ResolveArgs resolves the references in the step's named arguments.
func (r RefResolver) ResolveArgs(args values.Args) values.Args {
	out := make(values.Args, len(args))
	for k, v := range args {
		out[k] = r.Resolve(v)
	}
	return out
}

func isReference(s string) bool {
	return s == "$subject" || s == "$prev" || strings.HasPrefix(s, "$step.") ||
		strings.HasPrefix(s, "$subject.") || strings.HasPrefix(s, "$prev.")
}

// Resolve replaces "$subject", "$prev", "$step.<name>" and their
// ".first" / ".len" accessors with values from earlier steps.
func (r RefResolver) Resolve(v any) any {
	s, ok := v.(string)
	if !ok || !isReference(s) {
		return v
	}
	if val, found := r.values[s]; found {
		return val
	}
	base, accessor, cut := cutLast(s, ".")
	if !cut {
		return nil
	}
	switch accessor {
	case "first":
		return firstOf(r.values[base])
	case "len":
		return lenOf(r.values[base])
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

// GuardExpr holds the tokens of a step's When expression.
type GuardExpr struct {
	expr   string
	fields []string
}

func parseGuard(expr string) GuardExpr {
	return GuardExpr{expr: expr, fields: strings.Fields(expr)}
}

// Eval evaluates an empty guard, a truth test or a binary comparison.
func (g GuardExpr) Eval(r RefResolver) (bool, error) {
	switch len(g.fields) {
	case 0:
		return true, nil
	case 1:
		return truthy(r.Resolve(g.fields[0])), nil
	case 3:
		return compare(g.fields[1], r.Resolve(g.fields[0]), r.literal(g.fields[2]))
	}
	return false, fmt.Errorf("actions: cannot parse when guard %q", g.expr)
}

func truthy(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return !isNil(v)
}

func (r RefResolver) literal(s string) any {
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
	return r.Resolve(s)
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
