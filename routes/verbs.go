package routes

import (
	"slices"
	"strings"

	verbdefaults "ofam.dev/matomeru/defaults/verbs"
	"ofam.dev/ochazuke/core"
)

// OpenVerb is the verb every route alias runs.
const OpenVerb = "route.open"

// Verb is a composed verb record (data/nouns/verb.json): an id and the verbs
// it runs, in order, with their args.
type Verb struct {
	ID          string     `json:"id"`
	ComposedOf  []VerbStep `json:"composedOf"`
	Description string     `json:"description,omitempty"`
	// DefinedIn is the file the verb is read from (defaults/verbs/<file>);
	// Aliases stamps it.
	DefinedIn string `json:"definedIn,omitempty"`
}

// VerbStep is one verb a composed verb runs.
type VerbStep = verbdefaults.Step

// Aliases returns the bundled composed verbs that run one route.open step.
func Aliases() ([]Verb, error) {
	all, err := Composed()
	if err != nil {
		return nil, err
	}
	var out []Verb
	for _, v := range all {
		if v.IsOpenAlias() {
			out = append(out, v)
		}
	}
	return out, nil
}

// IsOpenAlias reports whether v runs one route.open step and nothing else.
func (v Verb) IsOpenAlias() bool {
	return len(v.ComposedOf) == 1 && v.ComposedOf[0].Verb == OpenVerb
}

// Composed returns every bundled composed verb: an id and the verbs it runs,
// in order, each with some of its args fixed and an optional when guard
// (route.open's aliases among them).
func Composed() ([]Verb, error) {
	rows, err := verbdefaults.Load()
	if err != nil {
		return nil, err
	}
	var out []Verb
	files, err := verbdefaults.FilesByID()
	if err != nil {
		return nil, err
	}
	for _, v := range rows {
		steps := slices.DeleteFunc(slices.Clone(v.ComposedOf), func(st VerbStep) bool { return strings.TrimSpace(st.Verb) == "" })
		if len(steps) > 0 && strings.TrimSpace(v.ID) != "" {
			out = append(out, Verb{ID: v.ID, Description: v.Description, ComposedOf: steps, DefinedIn: "defaults/verbs/" + files[v.ID]})
		}
	}
	return out, nil
}

// AliasArgs is the args an alias call runs route.open with: StepArgs of its
// one step.
func AliasArgs(v Verb, facts map[string]any, call map[string]any) map[string]any {
	return StepArgs(v.ComposedOf[0], facts, call)
}

// StepArgs is the args one step of a composed verb runs with: the step's own
// args, "$facts.<k>" values read from facts, with the call's args laid over
// them.
func StepArgs(step VerbStep, facts map[string]any, call map[string]any) map[string]any {
	return StepArgsFor(step, facts, call, nil)
}

// StepArgsFor is StepArgs with the command's subject: a step arg may also
// read "$args.<name>" (the call's arg of that name, so a composed verb's own
// param feeds a step's arg of another name), "$subject" or "$target" (the
// record the command acts on, as a ref: the focused record, or the member
// an over argument runs on), "$subject.id" and "$subject.kind". A name with
// no value reads as "".
func StepArgsFor(step VerbStep, facts map[string]any, call map[string]any, subject *core.Ref) map[string]any {
	out := map[string]any{}
	for k, val := range step.Args {
		out[k] = interpolateStep(val, facts, call, subject)
	}
	for k, val := range call {
		out[k] = val
	}
	return out
}

// interpolateStep reads the "$..." strings of a step arg, inside maps and
// lists too.
func interpolateStep(v any, facts, call map[string]any, subject *core.Ref) any {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "$") {
			return stepValue(x, facts, call, subject)
		}
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = interpolateStep(e, facts, call, subject)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = interpolateStep(e, facts, call, subject)
		}
		return out
	}
	return v
}

// stepValue reads one "$..." step arg; a name it does not know stays as it
// is (a later reader, such as the over argument's "$selection", reads it).
func stepValue(name string, facts, call map[string]any, subject *core.Ref) any {
	orEmpty := func(v any) any {
		if v == nil {
			return ""
		}
		return v
	}
	if fact, ok := strings.CutPrefix(name, "$facts."); ok {
		return orEmpty(facts[fact])
	}
	if arg, ok := strings.CutPrefix(name, "$args."); ok {
		return orEmpty(call[arg])
	}
	switch name {
	case "$subject", "$target":
		if subject == nil {
			return ""
		}
		return map[string]any{"kind": subject.Kind, "id": subject.ID}
	case "$subject.id":
		if subject == nil {
			return ""
		}
		return subject.ID
	case "$subject.kind":
		if subject == nil {
			return ""
		}
		return subject.Kind
	}
	return name
}
