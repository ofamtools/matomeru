package ui

import (
	"fmt"

	"ofam.dev/matomeru/subsystems/values"
)

// noSettings answers every setting with its fallback.
type noSettings struct{}

func (noSettings) String(_, fallback string) string  { return fallback }
func (noSettings) Bool(_ string, fallback bool) bool { return fallback }
func (noSettings) Int(_ string, fallback int) int    { return fallback }

func settingsOrDefault(s values.SettingsReader) values.SettingsReader {
	if s == nil {
		return noSettings{}
	}
	return s
}

// recordPage is the page a view with a record and no page of its own opens.
const recordPage = "record"

// Loader opens Page aggregates from routes. Every page, built in or the
// user's, is a values.PageConfig its PageSource answers for the route's view;
// Open builds it through one pipeline (config_loader.go).
type Loader struct {
	reader   values.GraphReader
	settings values.SettingsReader
	views    *ViewRegistry
	pages    values.PageSource
}

// NewLoader returns a Loader over reader and settings that opens the
// built-in pages (subsystems/ui/pages/*.json).
func NewLoader(reader values.GraphReader, settings values.SettingsReader, views *ViewRegistry) *Loader {
	return NewConfigLoader(reader, settings, views, EmbeddedPages())
}

// NewConfigLoader returns a Loader that opens the pages pages answers.
func NewConfigLoader(reader values.GraphReader, settings values.SettingsReader, views *ViewRegistry, pages values.PageSource) *Loader {
	if pages == nil {
		pages = EmbeddedPages()
	}
	return &Loader{reader: reader, settings: settingsOrDefault(settings), views: views, pages: pages}
}

// Open resolves route into a Page: the page named by the route's view, else
// (for a route with a record) the record page.
func (l *Loader) Open(route values.Route) (values.Page, error) {
	if l.reader == nil {
		return values.Page{}, fmt.Errorf("ui: no graph reader")
	}
	cfg, err := l.pageConfig(route)
	if err != nil {
		return values.Page{}, err
	}
	return l.build(cfg, cfg.ApplyRouteDefaults(route))
}

func (l *Loader) pageConfig(route values.Route) (values.PageConfig, error) {
	cfg, ok, err := l.pages.PageConfig(route.View)
	if err != nil || ok {
		return cfg, err
	}
	if route.Ref != nil {
		if cfg, ok, err = l.pages.PageConfig(recordPage); err != nil || ok {
			return cfg, err
		}
	}
	return values.PageConfig{}, fmt.Errorf("ui: no page for view %q", route.View)
}

// Mount puts base on a fresh Screen at Z=0 with the configured theme and size.
func (l *Loader) Mount(base values.Page) values.Screen {
	size := values.Size{Width: l.settings.Int("screen.width", 120), Height: l.settings.Int("screen.height", 40)}
	return values.NewScreen(base, l.settings.String("theme", "default"), size)
}

func routeKind(route values.Route) string {
	if route.SetSpec != nil && route.SetSpec.Kind != "" {
		return route.SetSpec.Kind
	}
	if k, ok := route.Params["kind"].(string); ok {
		return k
	}
	return ""
}

// pagedQuerySpec names the route's set or the requested fixed kind.
// It supplies page 1 when the route gives no pagination.
func pagedQuerySpec(route values.Route, fixed string) values.QuerySpec {
	spec := values.QuerySpec{Kind: routeKind(route)}
	if route.SetSpec != nil {
		spec = *route.SetSpec
	}
	if fixed != "" {
		spec = values.QuerySpec{Kind: fixed}
	}
	if spec.Page == nil {
		spec.Page = &values.Pagination{}
	}
	return spec
}

func (a *PageAssembler) querySet(fixed string) (values.RecordSet, error) {
	spec := pagedQuerySpec(a.route, fixed)
	set, err := a.reader.Query(spec)
	if err != nil {
		return values.RecordSet{}, fmt.Errorf("ui: query %s: %w", spec.Kind, err)
	}
	return set, nil
}

func (a *PageAssembler) pluralTitle(kind string) string {
	if s, ok := a.reader.Schema(kind); ok && s.Plural != "" {
		return s.Plural
	}
	if kind == "" {
		return "Records"
	}
	return kind
}

// nounColumns are the columns a nouns source draws.
var nounColumns = []string{"kind", "plural", "count"}

// nounRecord is the noun record naming kind, with the count of its records.
func (a *PageAssembler) nounRecord(kind string, count int) values.Record {
	schema, _ := a.reader.Schema("noun")
	schema.Kind, schema.SummaryField, schema.DefaultColumns = "noun", "kind", nounColumns
	fields := values.Map{"kind": kind, "plural": a.pluralTitle(kind), "count": count}
	return values.NewRecord(values.Ref{Kind: "noun", ID: kind}, schema, fields, a.reader, nil)
}
