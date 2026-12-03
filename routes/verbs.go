package routes

import (
	"strings"

	verbdefaults "ofam.dev/matomeru/defaults/verbs"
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
	all, err := SingleStep()
	if err != nil {
		return nil, err
	}
	var out []Verb
	for _, v := range all {
		if v.ComposedOf[0].Verb == OpenVerb {
			out = append(out, v)
		}
	}
	return out, nil
}

// SingleStep returns every bundled composed verb that runs one step, of any
// verb: a name for that verb with some of its args fixed (route.open's
// aliases among them).
func SingleStep() ([]Verb, error) {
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
		if len(v.ComposedOf) == 1 && strings.TrimSpace(v.ComposedOf[0].Verb) != "" && strings.TrimSpace(v.ID) != "" {
			out = append(out, Verb{ID: v.ID, Description: v.Description, ComposedOf: v.ComposedOf, DefinedIn: "defaults/verbs/" + files[v.ID]})
		}
	}
	return out, nil
}

// AliasArgs is the args an alias call runs route.open with: the alias's own
// args, "$facts.<k>" values read from facts, with the call's args laid over
// them.
func AliasArgs(v Verb, facts map[string]any, call map[string]any) map[string]any {
	out := map[string]any{}
	for k, val := range v.ComposedOf[0].Args {
		if name, ok := val.(string); ok {
			if fact, isFact := strings.CutPrefix(name, "$facts."); isFact {
				val = facts[fact]
				if val == nil {
					val = ""
				}
			}
		}
		out[k] = val
	}
	for k, val := range call {
		out[k] = val
	}
	return out
}
