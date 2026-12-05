package contextitems

import (
	"maps"
	"strings"
)

// Kind rows: how matomeru opens an item of each context kind is data, the
// "kinds" object of rules.json, with the user's context_rules.json laid over
// it per kind (Layer). open.target reads the row of the item's kind:
//
//   - show "target" (the default): the item's path or URL opens with the
//     first handler that matches it (handlers.json), the system opener when
//     none does.
//   - show "code": the value opens in the reader as a code block (with the
//     item's language).
//   - show "text": the value opens in the reader as text.
//   - open {command, args}: open.target runs that verb on the item instead,
//     with {{value}} (the item's value), {{path}} (its path or URL as a
//     handler would get it), {{line}} and {{ref}} (the context record as
//     kind:id) replaced in the string args.
//
// A kind with no row (one a user's rule adds) opens as "target".

// Presentations a kind row's Show may name.
const (
	ShowTarget = "target"
	ShowCode   = "code"
	ShowText   = "text"
)

// Shows lists every presentation a kind row may name.
var Shows = []string{ShowTarget, ShowCode, ShowText}

// KindSpec is one context kind's row.
type KindSpec struct {
	Show        string    `json:"show,omitempty"`
	Open        *KindOpen `json:"open,omitempty"`
	Description string    `json:"description,omitempty"`
}

// KindOpen is the verb an item of the kind opens with, and its args.
type KindOpen struct {
	Command string         `json:"command"`
	Args    map[string]any `json:"args,omitempty"`
}

// KindPlaceholders are the names a KindOpen arg may hold, as {{name}}.
var KindPlaceholders = []string{"value", "path", "line", "ref"}

// layerKinds lays the user's kind rows over base's, a whole row per kind.
func layerKinds(base, user map[string]KindSpec) map[string]KindSpec {
	if len(base) == 0 && len(user) == 0 {
		return nil
	}
	out := maps.Clone(base)
	if out == nil {
		out = map[string]KindSpec{}
	}
	maps.Copy(out, user)
	return out
}

// KindSpec is the row of kind: its presentation (ShowTarget when the row
// names none) and its open verb.
func (rs *Ruleset) KindSpec(kind string) KindSpec {
	spec := rs.file.Kinds[strings.ToLower(strings.TrimSpace(kind))]
	if spec.Show == "" {
		spec.Show = ShowTarget
	}
	return spec
}

// ExpandArgs is the open verb's args with each {{name}} of vals replaced in
// every string (inside maps and lists too).
func (o KindOpen) ExpandArgs(vals map[string]string) map[string]any {
	out, _ := expandAny(o.Args, vals).(map[string]any)
	if out == nil {
		out = map[string]any{}
	}
	return out
}

func expandAny(v any, vals map[string]string) any {
	switch x := v.(type) {
	case string:
		for k, val := range vals {
			x = strings.ReplaceAll(x, "{{"+k+"}}", val)
		}
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = expandAny(val, vals)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = expandAny(val, vals)
		}
		return out
	}
	return v
}
