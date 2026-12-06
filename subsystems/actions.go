// Package subsystems holds the thin high-level facades over each clean-room
// subsystem; the mid/low-level API lives on the returned result objects.
package subsystems

import (
	"ofam.dev/matomeru/subsystems/actions"
	"ofam.dev/matomeru/subsystems/values"
)

// ActionsFacade is the Evaluate -> Execute -> Cancel lifecycle over input.
type ActionsFacade struct{ engine *actions.Engine }

// NewActions builds the actions facade over a catalog, an optional app root
// responder, and global step handlers.
func NewActions(cat values.CatalogReader, appRoot values.Capable, globals map[string]func(values.RunState, values.Args) values.RunState) *ActionsFacade {
	return &ActionsFacade{engine: actions.New(cat, appRoot, globals)}
}

// Evaluate resolves one input event against the screen's live ResponderChain.
func (a *ActionsFacade) Evaluate(ev values.InputEvent, screen values.Screen) values.Evaluation {
	return a.engine.Evaluate(ev, screen)
}

// Execute runs a ready evaluation's command steps.
func (a *ActionsFacade) Execute(eval values.Evaluation) values.ActionRun {
	return a.engine.Execute(eval)
}

// Cancel clears a pending chord and cancels the run.
func (a *ActionsFacade) Cancel(run values.ActionRun) values.ActionRun { return a.engine.Cancel(run) }
