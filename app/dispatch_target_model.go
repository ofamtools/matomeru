package app

import (
	"strings"

	"ofam.dev/matomeru/data"
)

const dispatchPaneModelField = "agentModel"

// Keep the model of the default harness only when that harness is selected.
func applyDispatchDefaultModel(spec *data.DispatchTargetSpec, defaults data.DispatchTargetSpec) {
	if spec.Harness == defaults.Harness {
		spec.Model = defaults.Model
	}
}

// A harness without a modelFlag cannot select a model: launch without it and warn.
func (a *App) dispatchModelFields(fields map[string]any, spec data.DispatchTargetSpec, harnessName string) {
	if spec.Model == "" {
		return
	}
	entry, ok := a.resolveHarnessForLaunch(harnessName)
	if !ok || strings.TrimSpace(entry.ModelFlag) == "" {
		a.warn("harness %q has no modelFlag in harnesses.json; launching without model %q", harnessName, spec.Model)
		return
	}
	fields[dispatchPaneModelField] = spec.Model
}
