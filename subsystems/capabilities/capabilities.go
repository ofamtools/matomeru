// Package capabilities resolves and invokes live actions along a responder path.
package capabilities

import v "ofam.dev/matomeru/subsystems/values"

// run is the exact RunState type, shortened in the one-line delegates.
type run = v.RunState

// Capabilities holds a focused-first responder path.
type Capabilities struct {
	engine engine
}

// New holds a copy of the responder path and resolves actions as they are read.
func New(chain []v.Capable) Capabilities { return Capabilities{engine: newEngine(chain)} }

// Mapping returns the winning capability for each name.
func (c Capabilities) Mapping() map[string]v.Capability { return c.engine.mapping() }

// Get returns the first capability claiming action.
func (c Capabilities) Get(action string) (v.Capability, bool) { return c.engine.get(action, nil) }

// GetOwned returns the first capability from a responder with the given reference.
func (c Capabilities) GetOwned(action string, owner v.Ref) (v.Capability, bool) {
	return c.engine.get(action, &owner)
}

// Has reports whether any responder offers action.
func (c Capabilities) Has(action string) bool { return c.engine.has(action) }

// Names returns unique capability names in responder and declaration order.
func (c Capabilities) Names() []string { return c.engine.names() }

// Invoke applies the first capability claiming action to state and args.
func (c Capabilities) Invoke(a string, rs run, args v.Args) run { return c.engine.run(a, rs, args) }

// Mapping returns the winning capability for each name in chain.
func Mapping(chain []v.Capable) map[string]v.Capability { return New(chain).Mapping() }

// Get returns the first capability claiming action in chain.
func Get(chain []v.Capable, action string) (v.Capability, bool) { return New(chain).Get(action) }

// GetOwned resolves action on the responder identified by owner.
func GetOwned(chain []v.Capable, action string, owner v.Ref) (v.Capability, bool) {
	return New(chain).GetOwned(action, owner)
}

// Has reports whether any responder in chain offers action.
func Has(chain []v.Capable, action string) bool { return New(chain).Has(action) }

// Names returns the unique capability names in chain in focused-first order.
func Names(chain []v.Capable) []string { return New(chain).Names() }

// Invoke applies the first capability claiming action in chain to state and args.
func Invoke(ch []v.Capable, a string, s run, args v.Args) run { return New(ch).Invoke(a, s, args) }
