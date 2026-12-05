package app

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"ofam.dev/matomeru/defaults"
	"ofam.dev/matomeru/defaults/verbs"
	"ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

type commandCatalog struct {
	rows    []verbs.Verb
	sources map[string]map[string]string
}

var bundledCommands = sync.OnceValues(loadCommandSpecs)

func loadCommandSpecs() (commandCatalog, error) {
	rows, err := verbs.Load()
	if err != nil {
		return commandCatalog{}, err
	}

	providers := map[string]func() []string{
		"booleanSettings":  booleanSettingNames,
		"insertSources":    insertSourceIDs,
		"schemaFieldTypes": config.SchemaFieldTypes,
		"workViews":        func() []string { return workViewIDs(true) },
	}
	catalog := commandCatalog{rows: rows, sources: make(map[string]map[string]string)}
	for _, row := range rows {
		for param, source := range row.EnumSources {
			if !hasParamNamed(row.Params, param) {
				return commandCatalog{}, fmt.Errorf("defaults/verbs: %s: enum source for unknown parameter %q", row.ID, param)
			}
			if providers[source] == nil && !slices.Contains(liveChoiceSources, source) {
				return commandCatalog{}, fmt.Errorf("defaults/verbs: %s: unknown enum source %q", row.ID, source)
			}
		}
		if len(row.EnumSources) > 0 {
			defaults.ApplyEnumSources(row.Params, row.EnumSources, providers)
			catalog.sources[row.ID] = row.EnumSources
		}
	}
	return catalog, nil
}

func mustCommandCatalog() commandCatalog {
	catalog, err := bundledCommands()
	if err != nil {
		panic(err)
	}
	return catalog
}

// CommandSpecs returns the bundled specs of commands the app handles beyond
// core's built-ins, then the library modal commands (libraryCommandSpecs)
// the bundled catalog does not already describe.
func CommandSpecs() []core.CommandSpec {
	specs := bundledCommandSpecs()
	for _, spec := range libraryCommandSpecs() {
		if !slices.ContainsFunc(specs, func(s core.CommandSpec) bool { return s.ID == spec.ID }) {
			specs = append(specs, spec)
		}
	}
	return specs
}

func bundledCommandSpecs(ids ...string) []core.CommandSpec {
	rows := mustCommandCatalog().rows
	n := len(rows)
	if len(ids) > 0 {
		n = len(ids)
	}
	out := make([]core.CommandSpec, 0, n)
	for _, row := range rows {
		if len(ids) > 0 && !slices.Contains(ids, row.ID) {
			continue
		}
		s := row.CommandSpec
		s.Params = defaults.CloneParams(s.Params)
		s.Tags = slices.Clone(s.Tags)
		s.Meta, _ = defaults.CloneValue(s.Meta).(map[string]any)
		out = append(out, s)
	}
	return out
}

const (
	nounKindsChoiceSource  = "nounKinds"
	propertiesChoiceSource = "properties"
)

// liveChoiceSources are the choice sources read from the running store
// (commandChoiceProviders), not from the bundled catalog.
var liveChoiceSources = []string{nounKindsChoiceSource, propertiesChoiceSource}

// commandChoiceProviders exposes live sources to palette argument forms.
func (a *App) commandChoiceProviders() map[string]func() []string {
	return map[string]func() []string{
		nounKindsChoiceSource: sync.OnceValue(func() []string {
			schemas := a.Store.Registry().List()
			kinds := make([]string, 0, len(schemas))
			for _, schema := range schemas {
				kinds = append(kinds, schema.Kind)
			}
			return kinds
		}),
		// Every property of every noun, universal ones included: the prop
		// arg of the generic property verbs (prop_verbs.go).
		propertiesChoiceSource: sync.OnceValue(func() []string {
			var names []string
			for _, schema := range a.Store.Registry().List() {
				for _, f := range schema.AllFields() {
					if !slices.Contains(names, f.Name) {
						names = append(names, f.Name)
					}
				}
			}
			return names
		}),
	}
}

// internal reports whether a command only makes sense from its own key (typing
// into a filter, a picker's confirm), so the palette leaves it out.
func internal(spec core.CommandSpec) bool {
	on, _ := spec.Meta["internal"].(bool)
	return on || strings.HasPrefix(spec.ID, "motion.") || (strings.HasPrefix(spec.ID, "focus.") && spec.ID != CmdFocusHints) ||
		slices.Contains([]string{core.CmdModeSet, core.CmdModalOpen, core.CmdModalClose, core.CmdLayerPush, core.CmdLayerPop, core.CmdCountPush, core.CmdPageOpen}, spec.ID)
}
