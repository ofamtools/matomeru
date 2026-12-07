package capabilities

import (
	"fmt"
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

type engine struct {
	chain []values.Capable
}

func newEngine(chain []values.Capable) engine {
	return engine{chain: slices.Clone(chain)}
}

func (e engine) each(yield func(values.Capability) bool) {
	for _, responder := range e.chain {
		if responder == nil {
			continue
		}
		for _, capability := range responder.Capabilities() {
			if !yield(capability) {
				return
			}
		}
	}
}

func (e engine) mapping() map[string]values.Capability {
	mapping := make(map[string]values.Capability)
	for capability := range e.each {
		if _, exists := mapping[capability.Name]; !exists {
			mapping[capability.Name] = capability
		}
	}
	return mapping
}

func (e engine) get(action string) (values.Capability, bool) {
	for capability := range e.each {
		if capability.Name == action {
			return capability, true
		}
	}
	return values.Capability{}, false
}

func (e engine) has(action string) bool {
	_, exists := e.get(action)
	return exists
}

func (e engine) names() []string {
	seen := make(map[string]bool)
	var names []string
	for capability := range e.each {
		if !seen[capability.Name] {
			seen[capability.Name] = true
			names = append(names, capability.Name)
		}
	}
	return names
}

func (e engine) run(action string, state values.RunState, args values.Args) values.RunState {
	if state.Err() != nil {
		return state
	}
	capability, ok := e.get(action)
	if !ok || capability.Apply == nil {
		return state.Fail(fmt.Errorf("capabilities: no callable capability for %q", action))
	}
	return capability.Apply(state, args)
}
