// Package refiner collects record trees and manages their refinement lifecycle.
package refiner

import (
	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/messaging"
	"ofam.dev/matomeru/subsystems/values"
)

// Spawner starts an agent with the proposal prompt.
type Spawner interface {
	Spawn(agent, prompt string) error
}

// Refiner is the entry point for selecting, dispatching, and refining record trees.
type Refiner struct {
	engine *engine
}

// New wires the refiner to the store, mailbox, and event bus. For approval
// and restoration the writer must also implement AtomicWriter.
func New(reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator, mail *messaging.Messaging, bus *events.Events, spawner Spawner) *Refiner {
	return &Refiner{engine: &engine{reader: reader, writer: writer, creator: creator, mail: mail, bus: bus, spawner: spawner}}
}

// CollectSubtree gathers every descendant of each selected root.
func (r *Refiner) CollectSubtree(roots ...values.Ref) (Selection, error) {
	return r.engine.collect(roots, false)
}

// Dispatch creates an inspectable snapshot and sends a refinement request.
func (r *Refiner) Dispatch(spec RefineSpec) (Proposal, error) {
	return r.engine.dispatch(spec)
}

// RecordRewrite records the agent's drafts and their source lineage.
func (r *Refiner) RecordRewrite(proposalRef values.Ref, rewritten []RewrittenNode) (Proposal, error) {
	return r.engine.recordRewrite(proposalRef, rewritten)
}

// Approve activates drafts and archives every original in one change.
func (r *Refiner) Approve(proposalRef values.Ref) (Proposal, error) {
	return r.engine.approve(proposalRef)
}

// Reject archives the rejected draft proposal and retains the originals.
func (r *Refiner) Reject(proposalRef values.Ref, reason string) (Proposal, error) {
	return r.engine.reject(proposalRef, reason)
}

// RestoreOriginals restores the archive state of the originals and folds the rewrites.
func (r *Refiner) RestoreOriginals(proposalRef values.Ref) (Proposal, error) {
	return r.engine.restore(proposalRef)
}
