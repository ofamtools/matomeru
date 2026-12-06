package subsystems

import (
	"encoding/json"
	"slices"

	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/values"
)

// layeredSettings reads a setting from first, else from then.
type layeredSettings struct {
	first values.SettingsReader
	then  values.SettingsReader
}

func (s layeredSettings) String(key, fallback string) string {
	fallback = s.then.String(key, fallback)
	if s.first == nil {
		return fallback
	}
	return s.first.String(key, fallback)
}

func (s layeredSettings) Bool(key string, fallback bool) bool {
	fallback = s.then.Bool(key, fallback)
	if s.first == nil {
		return fallback
	}
	return s.first.Bool(key, fallback)
}

func (s layeredSettings) Int(key string, fallback int) int {
	fallback = s.then.Int(key, fallback)
	if s.first == nil {
		return fallback
	}
	return s.first.Int(key, fallback)
}

// registerConfigs registers every config kind in the registry (a builder
// that creates a config record, a source that pages them) and keeps the
// running catalog in step with the verb and binding records, and the
// records hierarchy with the noun records.
func (p *Prototype) registerConfigs() {
	for _, kind := range p.Config.Kinds() {
		p.Registry.Register(kind, p.configBuilder(kind))
		p.Registry.RegisterSource(kind, pagedSource(p.Config.Query, kind))
	}
	p.syncCatalog(p.Config.Kinds()...)
	p.Config.OnReload(p.applyConfigChange)
}

func (p *Prototype) configBuilder(kind string) func(values.Map) (values.Instance, error) {
	return func(props values.Map) (values.Instance, error) {
		rec, err := p.Config.Create(kind, props)
		if err != nil {
			return nil, err
		}
		return rec, nil
	}
}

// applyConfigChange brings the catalog to a changed verb or binding record
// (a moved binding is unbound from where it fired before) and the records
// hierarchy to a changed noun record. Pages, settings and every other kind
// are read live, so they need nothing here.
func (p *Prototype) applyConfigChange(c config.Change) {
	if c.IsReload() {
		p.syncCatalog(c.Kind())
		return
	}
	if before, ok := c.Before(); ok && c.Kind() == "binding" {
		if rule, err := as[values.BindingRule](before); err == nil {
			_, _ = p.Catalog.ForNoun(rule.NounKind).Unbind(rule)
		}
	}
	if after, ok := c.After(); ok {
		p.applyConfigRecord(after)
	}
}

// syncCatalog applies every record of kinds to the catalog.
func (p *Prototype) syncCatalog(kinds ...string) {
	for _, kind := range kinds {
		set, err := p.Config.Query(values.QuerySpec{Kind: kind})
		if err != nil {
			continue
		}
		for _, rec := range set.Items() {
			p.applyConfigRecord(rec)
		}
	}
}

// applyConfigRecord registers a verb record, binds a binding record, or
// sets a noun record's place in the records hierarchy.
func (p *Prototype) applyConfigRecord(rec values.Record) {
	switch rec.Kind() {
	case "noun":
		if spec, err := as[values.HierarchySpec](rec); err == nil && spec.Kind != "" {
			p.applyHierarchy(spec)
		}
	case "verb":
		if v, err := as[values.VerbSpec](rec); err == nil {
			_, _ = p.Catalog.Open().RegisterVerb(v)
		}
	case "binding":
		if rule, err := as[values.BindingRule](rec); err == nil {
			_, _ = p.Catalog.ForNoun(rule.NounKind).Bind(rule)
		}
	}
}

// as reads rec's properties into a T.
func as[T any](rec values.Record) (T, error) {
	var out T
	b, err := json.Marshal(rec.Raw())
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(b, &out)
}

// applyHierarchy sets want's parent, refs and paths in the records
// hierarchy wherever they differ from the live ones.
func (p *Prototype) applyHierarchy(want values.HierarchySpec) {
	cur := p.Records.Hierarchy()[want.Kind]
	if cur.Parent != want.Parent || !slices.Equal(cur.Refs, want.Refs) {
		p.Records.SetHierarchy(want.Kind, want.Parent, want.Refs)
	}
	for name := range cur.Paths {
		if _, kept := want.Paths[name]; !kept {
			p.Records.SetPath(want.Kind, name, nil)
		}
	}
	for name, hops := range want.Paths {
		if !slices.Equal(cur.Paths[name], hops) {
			p.Records.SetPath(want.Kind, name, hops)
		}
	}
}
