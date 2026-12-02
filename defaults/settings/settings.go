package settings

import (
	"fmt"
	"sync"

	"ofam.dev/matomeru/defaults"
	"ofam.dev/ochazuke/core"
)

// Catalog holds the setting specs and the Settings form's field order.
type Catalog struct {
	byName  map[string]core.ParamSpec
	order   []string
	sources map[string]string
}

var bundled = sync.OnceValues(load)

// Load reads the bundled settings and their form order.
func Load() (Catalog, error) { return bundled() }

func load() (Catalog, error) {
	rows, err := defaults.ReadRecords[core.ParamSpec](Files)
	if err != nil {
		return Catalog{}, fmt.Errorf("defaults/settings: %w", err)
	}
	if err := defaults.NormalizeParams(rows); err != nil {
		return Catalog{}, fmt.Errorf("defaults/settings: %w", err)
	}
	layout, err := defaults.ReadJSON[struct {
		Order       []string          `json:"order"`
		EnumSources map[string]string `json:"enumSources"`
	}](Files, "catalog/form.json")
	if err != nil {
		return Catalog{}, fmt.Errorf("defaults/settings: %w", err)
	}
	c := Catalog{byName: make(map[string]core.ParamSpec, len(rows)), order: layout.Order, sources: layout.EnumSources}
	for _, row := range rows {
		if _, duplicate := c.byName[row.Name]; duplicate || row.Name == "" {
			return Catalog{}, fmt.Errorf("defaults/settings: empty or duplicate key %q", row.Name)
		}
		c.byName[row.Name] = row
	}
	seen := make(map[string]bool, len(c.order))
	for _, name := range c.order {
		if _, ok := c.byName[name]; !ok || seen[name] {
			return Catalog{}, fmt.Errorf("defaults/settings: unknown or repeated key %q in form order", name)
		}
		seen[name] = true
	}
	for name := range c.sources {
		if !seen[name] {
			return Catalog{}, fmt.Errorf("defaults/settings: enum source for unknown form field %q", name)
		}
	}
	return c, nil
}

// MustLoad returns the bundled catalog or panics on invalid embedded data.
func MustLoad() Catalog {
	c, err := Load()
	if err != nil {
		panic(err)
	}
	return c
}

// Form returns the setting specs in display order, with supplied enum sources applied.
func (c Catalog) Form(choices map[string]func() []string) []core.ParamSpec {
	out := make([]core.ParamSpec, 0, len(c.order))
	for _, name := range c.order {
		p := c.byName[name]
		out = append(out, p)
	}
	out = defaults.CloneParams(out)
	defaults.ApplyEnumSources(out, c.sources, choices)
	return out
}

// Default returns the setting's bundled default, copied for the caller.
func (c Catalog) Default(name string) any {
	return defaults.CloneValue(c.byName[name].Default)
}

// Defaults returns the defaults of all settings, including config-file settings.
func (c Catalog) Defaults() map[string]any {
	out := make(map[string]any, len(c.byName))
	for name, p := range c.byName {
		out[name] = defaults.CloneValue(p.Default)
	}
	return out
}
