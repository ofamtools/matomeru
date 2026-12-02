package routes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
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
type VerbStep struct {
	Verb string         `json:"verb"`
	Args map[string]any `json:"args,omitempty"`
}

// Aliases reads the bundled composed verbs (defaults/verbs/*.json) that run
// one route.open step: each is route.open under its own name with its args.
func Aliases() ([]Verb, error) {
	names, err := fs.Glob(verbdefaults.Files, "*.json")
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var out []Verb
	for _, name := range names {
		b, err := fs.ReadFile(verbdefaults.Files, name)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		var verbs []Verb
		if err := dec.Decode(&verbs); err != nil {
			return nil, fmt.Errorf("defaults/verbs/%s: %w", name, err)
		}
		for _, v := range verbs {
			v.DefinedIn = "defaults/verbs/" + name
			if len(v.ComposedOf) == 1 && v.ComposedOf[0].Verb == OpenVerb && strings.TrimSpace(v.ID) != "" {
				out = append(out, v)
			}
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
