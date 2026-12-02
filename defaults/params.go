package defaults

import (
	"fmt"
	"maps"
	"slices"

	"ofam.dev/ochazuke/core"
)

// NormalizeParams restores the Go type of integer defaults decoded as JSON numbers.
func NormalizeParams(params []core.ParamSpec) error {
	for i, p := range params {
		if p.Type != core.ParamInt || p.Default == nil {
			continue
		}
		n, ok := p.Default.(float64)
		if !ok || float64(int(n)) != n {
			return fmt.Errorf("%s: invalid integer default %v", p.Name, p.Default)
		}
		params[i].Default = int(n)
	}
	return nil
}

// CloneParams copies the mutable parts of decoded parameter specs.
func CloneParams(params []core.ParamSpec) []core.ParamSpec {
	out := slices.Clone(params)
	for i, p := range out {
		out[i].Enum = slices.Clone(p.Enum)
		out[i].RefKinds = slices.Clone(p.RefKinds)
		out[i].Default = CloneValue(p.Default)
	}
	return out
}

// CloneValue copies lists and objects held in decoded defaults and metadata.
func CloneValue(value any) any {
	switch v := value.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		out := slices.Clone(v)
		for i, item := range v {
			out[i] = CloneValue(item)
		}
		return out
	case map[string]any:
		out := maps.Clone(v)
		for key, item := range v {
			out[key] = CloneValue(item)
		}
		return out
	default:
		return value
	}
}

// ApplyEnumSources fills the enums for sources available on this surface.
func ApplyEnumSources(params []core.ParamSpec, sources map[string]string, providers map[string]func() []string) {
	for i, p := range params {
		if choices := providers[sources[p.Name]]; choices != nil {
			params[i].Enum = slices.Clone(choices())
		}
	}
}
