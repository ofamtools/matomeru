package app

import (
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// runComposedVerb runs a one-step composed verb (defaults/verbs: an id, and
// one verb with some of its args fixed) through the engine's one trigger:
// the step's args, "$facts.<k>" read from the app facts, with the call's
// args laid over them. Every composed verb takes this path; route.open's
// aliases keep their own (routeOpen), which reads the same args.
func (a *App) runComposedVerb(s core.State, c core.Command, v routes.Verb) core.StepResult {
	facts := a.appFacts(s)
	actor := c.Actor
	if actor.Kind == "" {
		actor = User
	}
	cmd := core.Command{
		ID:      v.ComposedOf[0].Verb,
		Args:    routes.AliasArgs(v, facts, c.Args),
		Source:  c.Source,
		Actor:   actor,
		Target:  c.Target,
		Targets: c.Targets,
		Count:   c.Count,
	}
	step := a.Engine.Step(s, ui.ContextChain(a.View(s), s.ActiveFrame().FocusID, facts), core.CommandEvent{Command: cmd})
	for _, eff := range step.Effects {
		a.effect(eff)
	}
	return core.Next(step.State)
}
