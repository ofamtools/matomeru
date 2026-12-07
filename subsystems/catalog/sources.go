package catalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"

	"ofam.dev/matomeru/defaults/routes"
	"ofam.dev/matomeru/defaults/verbs"
	"ofam.dev/matomeru/subsystems/values"
)

// seedFiles holds the prototype's verb declarations and per-noun bindings.
//
//go:embed verbs.json bindings.json
var seedFiles embed.FS

func seedVerbs() ([]values.VerbSpec, error) {
	return readJSON[values.VerbSpec](seedFiles, "verbs.json")
}

func seedBindings() ([]values.BindingRule, error) {
	return readJSON[values.BindingRule](seedFiles, "bindings.json")
}

// bundledVerbs reads defaults/verbs in registration order.
func bundledVerbs() ([]values.VerbSpec, error) {
	rows, err := verbs.Load()
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	out := make([]values.VerbSpec, 0, len(rows))
	for _, row := range rows {
		out = append(out, verbSpec(row))
	}
	return out, nil
}

func verbSpec(row verbs.Verb) values.VerbSpec {
	noun, method := SplitVerbID(row.ID)
	spec := values.VerbSpec{ID: row.ID, NounKind: noun, Method: method, Description: row.Description}
	for _, p := range row.Params {
		spec.Params = append(spec.Params, values.ParamSpec{
			Name:        p.Name,
			Type:        string(p.Type),
			Required:    p.Required,
			Enum:        slices.Clone(p.Enum),
			Description: p.Description,
		})
	}
	for _, step := range row.ComposedOf {
		spec.ComposedOf = append(spec.ComposedOf, stepSpec(step))
	}
	return spec
}

// stepSpec keeps a step's target as its "target" arg: values.StepSpec has no
// field for it, and an arg the step already names wins.
func stepSpec(step verbs.Step) values.StepSpec {
	out := values.StepSpec{Verb: step.Verb, When: step.When}
	if len(step.Args) > 0 || step.Target != nil {
		out.Args = make(values.Args, len(step.Args)+1)
		if step.Target != nil {
			out.Args["target"] = step.Target
		}
		for k, v := range step.Args {
			out.Args[k] = v
		}
	}
	return out
}

// bundledRoutes reads every defaults/routes file, in file name order.
func bundledRoutes() ([]values.RouteSpec, error) {
	names, err := fs.Glob(routes.Files, "*.json")
	if err != nil {
		return nil, fmt.Errorf("catalog: routes: %w", err)
	}
	var out []values.RouteSpec
	for _, name := range names {
		rows, err := readJSON[values.RouteSpec](routes.Files, name)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

func readJSON[T any](files fs.FS, name string) ([]T, error) {
	b, err := fs.ReadFile(files, name)
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	var rows []T
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("catalog: %s: %w", name, err)
	}
	return rows, nil
}

// DefaultVerbs returns local declarations followed by the shared defaults
// they inherit. Each verb ID has one effective definition.
func DefaultVerbs() ([]values.VerbSpec, error) {
	seed, err := seedVerbs()
	if err != nil {
		return nil, err
	}
	bundled, err := bundledVerbs()
	if err != nil {
		return nil, err
	}
	local := make(map[string]bool, len(seed))
	for _, verb := range seed {
		local[verb.ID] = true
	}
	for _, verb := range bundled {
		if !local[verb.ID] {
			seed = append(seed, verb)
		}
	}
	return seed, nil
}

// DefaultBindings returns the binding rules a new Engine binds.
func DefaultBindings() ([]values.BindingRule, error) { return seedBindings() }

// RuleID names a rule by where it fires: two rules with the same ID cannot both be bound.
func RuleID(rule values.BindingRule) string { return ruleID(rule) }
