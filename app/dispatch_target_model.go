package app

import (
	"fmt"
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

func (a *App) dispatchModelFields(fields map[string]any, spec data.DispatchTargetSpec, harnessName string) error {
	if spec.Model == "" {
		return nil
	}
	entry, ok := a.resolveHarnessForLaunch(harnessName)
	if !ok || strings.TrimSpace(entry.ModelFlag) == "" {
		return fmt.Errorf("harness %q needs a modelFlag in harnesses.json to select model %q", harnessName, spec.Model)
	}
	fields[dispatchPaneModelField] = spec.Model
	return nil
}
