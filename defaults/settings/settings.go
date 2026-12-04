package settings

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"ofam.dev/matomeru/defaults"
	"ofam.dev/ochazuke/core"
)

// Catalog holds the setting specs and the Settings form's field order and
// view.
type Catalog struct {
	byName   map[string]core.ParamSpec
	order    []string
	sources  map[string]string
	view     FormView
	filter   *FormFilter
	sections sectionRules
}

// FormView is how a form modal takes its layout from the settings
// (catalog/form.json "view"): the modal it applies to, the setting whose
// value picks the form's geometry through Layouts, the setting that turns on
// short labels, the filter it declares while form.filter is on, and the
// setting that starts that filter when the modal opens. An empty setting
// name leaves that part alone.
type FormView struct {
	Modal        string                `json:"modal"`
	Layout       string                `json:"layout"`
	Layouts      map[string]FormLayout `json:"layouts"`
	ShortLabels  string                `json:"shortLabels"`
	Filter       *FormFilter           `json:"filter"`
	FilterOnOpen string                `json:"filterOnOpen"`
}

// FormLayout is one geometry of the one form renderer: the grouping of the
// fields (the form's GroupBy: "", "prefix" or "prefix-full") and, when
// SectionWidth > 0, the width ratio of the section list drawn beside the
// selected section's fields (catalog/sections.json).
type FormLayout struct {
	GroupBy      string  `json:"groupBy"`
	SectionWidth float64 `json:"sectionWidth"`
}

// FormFilter is the filter a form view declares: the filter bar's prefix and
// the item fields a query matches (the host turns it into a ui.FilterSpec).
type FormFilter struct {
	Prefix string   `json:"prefix"`
	Fields []string `json:"fields"`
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
		Filter      *FormFilter       `json:"filter"`
		View        FormView          `json:"view"`
	}](Files, "catalog/form.json")
	if err != nil {
		return Catalog{}, fmt.Errorf("defaults/settings: %w", err)
	}
	sections, err := loadSections()
	if err != nil {
		return Catalog{}, fmt.Errorf("defaults/settings: %w", err)
	}
	c := Catalog{byName: make(map[string]core.ParamSpec, len(rows)), order: layout.Order, sources: layout.EnumSources, view: layout.View, filter: layout.Filter, sections: sections}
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
	for _, name := range []string{c.view.Layout, c.view.ShortLabels, c.view.FilterOnOpen} {
		if _, ok := c.byName[name]; name != "" && !ok {
			return Catalog{}, fmt.Errorf("defaults/settings: form view names unknown setting %q", name)
		}
	}
	for _, v := range c.byName[c.view.Layout].Enum {
		if _, ok := c.view.Layouts[v]; !ok {
			return Catalog{}, fmt.Errorf("defaults/settings: form view has no layout for %s value %q", c.view.Layout, v)
		}
	}
	return c, nil
}

// View returns the Settings form's view row, copied for the caller.
func (c Catalog) View() FormView {
	v := c.view
	v.Layouts = maps.Clone(v.Layouts)
	if v.Filter != nil {
		f := *v.Filter
		f.Fields = slices.Clone(f.Fields)
		v.Filter = &f
	}
	return v
}

// FormFilter returns the filter every form modal declares while form.filter
// is on (catalog/form.json "filter"), copied for the caller; a form view's
// own filter replaces it for the view's modal. Nil when the catalog has none.
func (c Catalog) FormFilter() *FormFilter {
	if c.filter == nil {
		return nil
	}
	f := *c.filter
	f.Fields = slices.Clone(f.Fields)
	return &f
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
