package verbs

import (
	"fmt"
	"io/fs"

	"ofam.dev/matomeru/defaults"
	"ofam.dev/ochazuke/core"
)

// Verb holds registry metadata and the optional steps of a composed verb.
type Verb struct {
	core.CommandSpec
	ComposedOf  []Step            `json:"composedOf,omitempty"`
	EnumSources map[string]string `json:"enumSources,omitempty"`
}

// Step is one verb a composed verb runs with its arguments.
type Step struct {
	Verb string         `json:"verb"`
	Args map[string]any `json:"args,omitempty"`
	// When is a guard over facts.* and settings.* (the bindings when
	// language), read just before the step runs; a step whose guard does not
	// hold is skipped.
	When string `json:"when,omitempty"`
	// Target names the record the step acts on (a ref, "kind:id", or a
	// "$..." value read like an arg, such as "$args.tweak"); empty acts on
	// the composed verb's own target.
	Target any `json:"target,omitempty"`
}

// Load reads verb records in registration order. New IDs absent from the order
// file follow the listed IDs, in file and row order.
func Load() ([]Verb, error) {
	rows, err := defaults.ReadRecords[Verb](Files)
	if err != nil {
		return nil, fmt.Errorf("defaults/verbs: %w", err)
	}
	order, err := defaults.ReadJSON[[]string](Files, "catalog/order.json")
	if err != nil {
		return nil, fmt.Errorf("defaults/verbs: %w", err)
	}
	byID := make(map[string]Verb, len(rows))
	for _, v := range rows {
		if _, duplicate := byID[v.ID]; duplicate || v.ID == "" {
			return nil, fmt.Errorf("defaults/verbs: empty or duplicate ID %q", v.ID)
		}
		if err := defaults.NormalizeParams(v.Params); err != nil {
			return nil, fmt.Errorf("defaults/verbs: %s: %w", v.ID, err)
		}
		if raw, hasKinds := v.Meta["kinds"]; hasKinds {
			kinds, err := stringList(raw)
			if err != nil {
				return nil, fmt.Errorf("defaults/verbs: %s: kinds: %w", v.ID, err)
			}
			v.Meta["kinds"] = kinds
		}
		byID[v.ID] = v
	}
	out := make([]Verb, 0, len(rows))
	for _, id := range order {
		v, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("defaults/verbs: unknown or repeated ID %q in registration order", id)
		}
		out = append(out, v)
		delete(byID, id)
	}
	for _, v := range rows {
		if remaining, ok := byID[v.ID]; ok {
			out = append(out, remaining)
		}
	}
	return out, nil
}

func stringList(value any) ([]string, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("expected a list of strings")
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("expected a string, got %T", item)
		}
		out = append(out, s)
	}
	return out, nil
}

// FilesByID maps each verb ID to the top-level JSON file it is read from, so a
// verb record can say where it is defined.
func FilesByID() (map[string]string, error) {
	names, err := fs.Glob(Files, "*.json")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, name := range names {
		rows, err := defaults.ReadJSON[[]Verb](Files, name)
		if err != nil {
			return nil, fmt.Errorf("defaults/verbs: %w", err)
		}
		for _, v := range rows {
			out[v.ID] = name
		}
	}
	return out, nil
}
