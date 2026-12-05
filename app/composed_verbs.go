package app

import (
	"maps"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// runComposedVerb runs a composed verb (defaults/verbs: an id and the verbs
// it runs, in order) through the engine's one trigger, one step after the
// other: each step's args, "$facts.<k>" read from the facts a binding reads
// at the focus (composedFacts) as they are after the steps before it, with
// the call's args laid over them. The verb's declared param defaults fill
// the call's missing args first (routes.WithDefaults). A step with a when
// guard runs only when the guard holds (composedStepHolds). "$args.<name>",
// "$subject" and "$target" read the call's args and the record the command
// acts on, "$subject.<property>" and "$args.<name>.<property>" any property
// of those records (routes.StepArgsWith). A step with a target acts on the
// record it names (routes.StepTarget), else on the command's target.
// Every composed verb takes this path; route.open's one-step aliases keep
// their own (routeOpen), which reads args the same way.
func (a *App) runComposedVerb(s core.State, c core.Command, v routes.Verb) core.StepResult {
	actor := c.Actor
	if actor.Kind == "" {
		actor = User
	}
	var subject *core.Ref
	if ref, ok := a.subject(s, c); ok {
		subject = &ref
	}
	props := a.storeProps()
	// A call arg the keymap left as a reference ("$subject.tweak" in a
	// binding row) is read like a step arg, so a key row can pass any
	// property of the record it runs on.
	callArgs, _ := routes.InterpolateArgsWith(c.Args, a.composedFacts(s), nil, subject, props).(map[string]any)
	call := routes.WithDefaultsWith(v.Params, callArgs, a.composedFacts(s), subject, props)
	for _, step := range v.ComposedOf {
		facts := a.composedFacts(s)
		args := routes.StepArgsWith(step, facts, call, subject, props)
		if !a.composedStepHolds(step, facts, args) {
			continue
		}
		cmd := core.Command{ID: step.Verb, Args: args, Source: c.Source, Actor: actor, Target: c.Target, Targets: c.Targets, Count: c.Count}
		if ref, ok := routes.StepTarget(step, facts, call, subject, props); ok {
			cmd.Target, cmd.Targets = &ref, nil
		}
		res := a.Engine.Step(s, ui.ContextChain(a.View(s), s.ActiveFrame().FocusID, a.appFacts(s)), core.CommandEvent{Command: cmd})
		for _, eff := range res.Effects {
			a.effect(eff)
		}
		s = res.State
	}
	return core.Next(s)
}

// storeProps reads any property of a record through the store (served
// records as their source serves them), for "$subject.<property>".
func (a *App) storeProps() routes.PropReader {
	return StoreProps(a.Store)
}

// StoreProps is a routes.PropReader over store.
func StoreProps(store *data.Store) routes.PropReader {
	return func(ref core.Ref, prop string) (any, bool) {
		if store == nil {
			return nil, false
		}
		rec, err := store.GetCurrent(ref)
		if err != nil || rec == nil {
			return nil, false
		}
		return store.PropertyValue(*rec, prop), true
	}
}

// composedFacts is the facts a binding reads at the focused node
// (core.ChainFacts over the context chain, the app facts outermost), so a
// step's "$facts.field" names the property under the cursor as a binding
// row's does.
func (a *App) composedFacts(s core.State) map[string]any {
	return core.ChainFacts(ui.ContextChain(a.View(s), s.ActiveFrame().FocusID, a.appFacts(s)))
}

// composedStepHolds evaluates a step's when guard over the app facts, the
// settings (settings.*), and the properties of the record the step's to
// argument names (facts.to.<property>): the language binding guards use. A
// guard that does not parse says so and skips the step.
func (a *App) composedStepHolds(step routes.VerbStep, facts, args map[string]any) bool {
	if step.When == "" {
		return true
	}
	env := maps.Clone(facts)
	if env == nil {
		env = map[string]any{}
	}
	env["settings"] = routes.Nest(a.settingsMap())
	if ref, ok := relationEndArg(args["to"], nil); ok && a.Store != nil {
		if rec, err := a.Store.Get(ref); err == nil && rec != nil {
			env["to"] = a.propertyValues(*rec)
		}
	}
	held, err := routes.Guard(step.When, env)
	if err != nil {
		a.say("%s: when %q: %v", step.Verb, step.When, err)
	}
	return held
}
