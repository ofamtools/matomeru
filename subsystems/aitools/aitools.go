// Package aitools is the clean-room AI tools subsystem: it discovers every
// skill, agent, command and tool installed for the harness CLIs and built
// into Matomeru, runs a tool as a tracked ai_run scoped to a base directory
// and its subdirectories, tracks the artifacts a run produces, and opens
// each artifact with any of the openers that fit it. Tools, runs, artifacts
// and openers all read as records (Reader), so pages list them like any
// other noun.
package aitools

import "ofam.dev/matomeru/subsystems/values"

// AITools is the AI tools subsystem's entry point.
type AITools struct {
	engine *engine
}

// New returns the subsystem configured by opts.
func New(opts Options) *AITools { return &AITools{engine: newEngine(resolve(opts))} }

// Discover scans every root and the built-in assets again and returns the
// tools found, one per (toolKind, name).
func (a *AITools) Discover() (values.RecordSet, error) { return a.engine.Discover() }

// Prepare records spec as a draft ai_run without starting it.
func (a *AITools) Prepare(spec RunSpec) (values.Record, error) { return a.engine.Prepare(spec) }

// Invoke records spec as an ai_run and starts it through the Spawner. The
// run is recorded even when the spawn fails (its runStatus says so).
func (a *AITools) Invoke(spec RunSpec) (values.Record, error) { return a.engine.Invoke(spec) }

// Start invokes an existing draft or retries a failed run.
func (a *AITools) Start(ref values.Ref) (values.Record, error) { return a.engine.Start(ref) }

// RecordArtifact tracks uri as an artifact of run runID.
func (a *AITools) RecordArtifact(runID, uri, title string) (values.Record, error) {
	return a.engine.RecordArtifact(runID, uri, title)
}

// OpenersFor returns every opener that fits uri, the optimal one first.
func (a *AITools) OpenersFor(uri string) []OpenerSpec { return a.engine.OpenersFor(uri) }

// Open runs opener openerID ("" for the optimal one) on the artifact ref
// names; ref may also name one opener record of an artifact.
func (a *AITools) Open(ref values.Ref, openerID string) (OpenerSpec, error) {
	return a.engine.Open(ref, openerID)
}

// Reader returns tools, runs, artifacts and openers as records.
func (a *AITools) Reader() values.GraphReader { return a.engine }
