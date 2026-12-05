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
	// Params are the verb's declared params: a default fills a call that
	// leaves the param out (WithDefaults) before the steps run.
	Params []core.ParamSpec `json:"params,omitempty"`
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
			out = append(out, Verb{ID: v.ID, Description: v.Description, ComposedOf: steps, Params: v.Params, DefinedIn: "defaults/verbs/" + files[v.ID]})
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
	out, _ := InterpolateArgs(step.Args, orNone(facts), orNone(call), subject).(map[string]any)
	if out == nil {
		out = map[string]any{}
	}
	for k, val := range call {
		out[k] = val
	}
	return out
}

// InterpolateArgs reads the "$..." strings of v, inside maps and lists too,
// through ochazuke's one interpolator (core.Interpolate, which also reads
// binding args): "$facts.<k>" from facts, "$args.<name>" from call,
// "$subject", "$target", "$subject.id" and "$subject.kind" from subject. A
// group the caller passes nil for (no facts, no call args) leaves its names
// for a later reader, as every name it does not know (the over argument's
// "$selection") stays.
func InterpolateArgs(v any, facts, call map[string]any, subject *core.Ref) any {
	return core.Interpolate(v, func(name string) (any, bool) {
		return stepValue(name, facts, call, subject)
	})
}

// WithDefaults is call with each declared param's default filled in where
// the call leaves the param missing or empty; a default's own "$..."
// references read like a step arg's (InterpolateArgs).
func WithDefaults(params []core.ParamSpec, call, facts map[string]any, subject *core.Ref) map[string]any {
	out := make(map[string]any, len(call)+len(params))
	for k, v := range call {
		out[k] = v
	}
	for _, p := range params {
		if p.Default == nil {
			continue
		}
		if v, ok := out[p.Name]; ok && v != nil && v != "" {
			continue
		}
		out[p.Name] = InterpolateArgs(p.Default, orNone(facts), orNone(call), subject)
	}
	return out
}

// orNone is m, or an empty map for nil: every name of its group reads as
// "" rather than staying for a later reader.
func orNone(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// stepValue reads one "$..." step arg; ok is false for a name it does not
// know (a later reader, such as the over argument's "$selection", reads it).
func stepValue(name string, facts, call map[string]any, subject *core.Ref) (any, bool) {
	orEmpty := func(v any) any {
		if v == nil {
			return ""
		}
		return v
	}
	if fact, ok := strings.CutPrefix(name, "$facts."); ok {
		return orEmpty(facts[fact]), facts != nil
	}
	if arg, ok := strings.CutPrefix(name, "$args."); ok {
		return orEmpty(call[arg]), call != nil
	}
	switch name {
	case "$subject", "$target":
		if subject == nil {
			return "", true
		}
		return map[string]any{"kind": subject.Kind, "id": subject.ID}, true
	case "$subject.id":
		if subject == nil {
			return "", true
		}
		return subject.ID, true
	case "$subject.kind":
		if subject == nil {
			return "", true
		}
		return subject.Kind, true
	}
	return nil, false
}
