package actions

import "ofam.dev/matomeru/subsystems/values"

// Actions is the actions subsystem's entry point: the Evaluate -> Execute ->
// Cancel lifecycle over input.
type Actions struct {
	engine *engine
}

// New builds the actions subsystem over a catalog, an optional app root
// responder, and global step handlers.
func New(cat values.CatalogReader, root values.Capable, steps map[string]StepFunc) *Actions {
	return &Actions{engine: newEngine(cat, root, steps)}
}

// Evaluate resolves one input event against the screen's live ResponderChain.
func (a *Actions) Evaluate(ev values.InputEvent, screen values.Screen) values.Evaluation {
	return a.engine.Evaluate(ev, screen)
}

// Execute runs a ready evaluation's command steps.
func (a *Actions) Execute(eval values.Evaluation) values.ActionRun {
	return a.engine.Execute(eval)
}

// Cancel clears a pending chord and cancels the run.
func (a *Actions) Cancel(run values.ActionRun) values.ActionRun { return a.engine.Cancel(run) }
