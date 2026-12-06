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

type opener func(l *Loader, route values.Route) (values.Page, error)

// recordRegionKinds maps a single-record view to the Region kind hosting it.
var recordRegionKinds = map[string]values.RegionKind{
	"show":     values.RegionDetail,
	"edit":     values.RegionForm,
	"screen":   values.RegionTerminal,
	"markdown": values.RegionMarkdown,
	"inspect":  values.RegionDetail,
}

// Loader opens Page aggregates from routes through the graph reader.
type Loader struct {
	reader   values.GraphReader
	settings values.SettingsReader
	views    *ViewRegistry
	openers  map[string]opener
}

// NewLoader returns a Loader over reader and settings.
func NewLoader(reader values.GraphReader, settings values.SettingsReader, views *ViewRegistry) *Loader {
	l := &Loader{reader: reader, settings: settingsOrDefault(settings), views: views}
	l.openers = map[string]opener{
		"index":    (*Loader).openIndex,
		"explorer": (*Loader).openExplorer,
		"portal":   (*Loader).openPortal,
		"rich":     (*Loader).openRich,
	}
	for view := range recordRegionKinds {
		l.openers[view] = (*Loader).openRecord
	}
	return l
}

// Open resolves route into a Page. A view with no opener of its own opens
// its route's record in one region drawn by the adapter of the same key.
func (l *Loader) Open(route values.Route) (values.Page, error) {
	if l.reader == nil {
		return values.Page{}, fmt.Errorf("ui: no graph reader")
	}
	if open, ok := l.openers[route.View]; ok {
		return open(l, route)
	}
	if route.Ref != nil {
		return l.openRecord(route)
	}
	return values.Page{}, fmt.Errorf("ui: no page for view %q", route.View)
}

// Mount puts base on a fresh Screen at Z=0 with the configured theme and size.
func (l *Loader) Mount(base values.Page) values.Screen {
	size := values.Size{Width: l.settings.Int("screen.width", 120), Height: l.settings.Int("screen.height", 40)}
	return values.NewScreen(base, l.settings.String("theme", "default"), size)
}

func (l *Loader) page(route values.Route, title string, regions ...values.Region) values.Page {
	spec := values.PageSpec{
		ID: route.Key(), Title: title, Route: route, Regions: regions,
		Reader: l.reader, Settings: l.settings, Loader: l,
	}
	if len(regions) > 0 {
		spec.FocusID = regions[0].ID()
	}
	return values.NewPage(spec)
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

func (l *Loader) querySet(route values.Route) (values.RecordSet, string, error) {
	kind := routeKind(route)
	spec := values.QuerySpec{Kind: kind}
	if route.SetSpec != nil {
		spec = *route.SetSpec
	}
	if spec.Page == nil {
		// A UI page never reads a whole noun: it asks for page 1.
		spec.Page = &values.Pagination{}
	}
	set, err := l.reader.Query(spec)
	if err != nil {
		return values.RecordSet{}, kind, fmt.Errorf("ui: query %s: %w", kind, err)
	}
	return set, kind, nil
}

func (l *Loader) pluralTitle(kind string) string {
	if s, ok := l.reader.Schema(kind); ok && s.Plural != "" {
		return s.Plural
	}
	if kind == "" {
		return "Records"
	}
	return kind
}

// openIndex builds the noun index: a list on the left and, on the right, a
// detail region that follows the list's selection (defaults/pages/noun_index.json).
func (l *Loader) openIndex(route values.Route) (values.Page, error) {
	set, kind, err := l.querySet(route)
	if err != nil {
		return values.Page{}, err
	}
	title := l.pluralTitle(kind)
	listID := route.Key() + "/noun.table"
	list := values.NewRegion(values.RegionSpec{
		ID: listID, Title: title, Kind: values.RegionList,
		ViewKey:    l.settings.String("index.view", "table"),
		Decorators: []string{"flag_gutter"}, Nav: values.NewNav(title, set),
	})
	detail := values.NewRegion(values.RegionSpec{
		ID: route.Key() + "/noun.detail", Title: "Detail", Kind: values.RegionDetail,
		ViewKey: "show", Follows: listID,
	})
	return l.page(route, title, list, detail), nil
}

// openRecord loads route.Ref into a single region drawn by route.View.
func (l *Loader) openRecord(route values.Route) (values.Page, error) {
	if route.Ref == nil {
		return values.Page{}, fmt.Errorf("ui: view %q needs a record", route.View)
	}
	rec, err := l.reader.Load(*route.Ref)
	if err != nil {
		return values.Page{}, fmt.Errorf("ui: load %s: %w", route.Ref, err)
	}
	kind, ok := recordRegionKinds[route.View]
	if !ok {
		kind = values.RegionDetail
	}
	spec := values.RegionSpec{
		ID: route.Key() + "/" + route.View, Title: rec.Title(), Kind: kind, ViewKey: route.View,
		Nav: values.NewNav(rec.Title(), values.NewRecordSet([]values.Record{rec}, l.reader)),
	}
	if kind == values.RegionTerminal {
		spec.PaneID = rec.Ref().ID
	}
	if kind == values.RegionMarkdown {
		spec.Markdown = rec.Field(l.settings.String("markdown.field", "body")).DisplayText()
	}
	return values.NewPage(values.PageSpec{
		ID: route.Key(), Title: rec.Title(), Record: rec, Route: route,
		FocusID: spec.ID, Regions: []values.Region{values.NewRegion(spec)},
		Reader: l.reader, Settings: l.settings, Loader: l,
	}), nil
}

// openPortal lists panes with the lanes and pages they link to; the right
// region follows the selection and draws each record's own default view
// (a pane's screen, a lane's show).
func (l *Loader) openPortal(route values.Route) (values.Page, error) {
	panes, err := l.reader.Query(values.QuerySpec{Kind: "pane", Page: &values.Pagination{}})
	if err != nil {
		return values.Page{}, fmt.Errorf("ui: query panes: %w", err)
	}
	nav := values.NewGroupedNav("Portal",
		values.NewGroup("Panes", panes),
		values.NewGroup("Lanes", panes.Related("lane")),
		values.NewGroup("Pages", panes.Related("ui.page")),
	)
	navID := route.Key() + "/nav"
	left := values.NewRegion(values.RegionSpec{
		ID: navID, Title: "Portal", Kind: values.RegionNav, ViewKey: "grouped",
		Decorators: []string{"lane_strip", "lane_bars", "needs_me_strip"}, Nav: nav,
	})
	right := values.NewRegion(values.RegionSpec{ID: route.Key() + "/focus", Title: "Focus", Kind: values.RegionDetail, Follows: navID})
	return l.page(route, "Portal", left, right), nil
}

// openRich draws a queried set as grouped headings over compact cards.
func (l *Loader) openRich(route values.Route) (values.Page, error) {
	set, kind, err := l.querySet(route)
	if err != nil {
		return values.Page{}, err
	}
	title := l.pluralTitle(kind)
	nav := values.NewNav(title, set)
	if field, ok := route.Params["groupBy"].(string); ok && field != "" {
		nav = values.NewGroupedNav(title, set.GroupBy(field)...)
	}
	region := values.NewRegion(values.RegionSpec{
		ID: route.Key() + "/rich", Title: title, Kind: values.RegionNav, ViewKey: "rich",
		Decorators: []string{"flag_gutter"}, Nav: nav,
	})
	return l.page(route, title, region), nil
}

// nounColumns are the columns the explorer's noun list draws.
var nounColumns = []string{"kind", "plural", "count"}

// nounRecord is the noun record naming kind, with the count of its records.
func (l *Loader) nounRecord(kind string, count int) values.Record {
	schema, _ := l.reader.Schema("noun")
	schema.Kind, schema.SummaryField, schema.DefaultColumns = "noun", "kind", nounColumns
	fields := values.Map{"kind": kind, "plural": l.pluralTitle(kind), "count": count}
	return values.NewRecord(values.Ref{Kind: "noun", ID: kind}, schema, fields, l.reader, nil)
}

// openExplorer lists the noun kinds named by the route's "kinds" param on
// the left, each with its record count (one COUNT(*) and a one-row page: no
// noun's records are loaded). The right region previews the selected noun's
// first page in debounced mode: it loads only once the selection rests
// (values.Screen.SyncPreviews), never while the cursor is moving.
func (l *Loader) openExplorer(route values.Route) (values.Page, error) {
	kinds := values.Args(route.Params).Strings("kinds")
	nouns := make([]values.Record, 0, len(kinds))
	var warnings []string
	for _, kind := range kinds {
		set, err := l.reader.Query(values.QuerySpec{Kind: kind, Page: &values.Pagination{Number: 1, Size: 1}})
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("ui: count %s: %v", kind, err))
		}
		nouns = append(nouns, l.nounRecord(kind, set.TotalItems()))
	}
	listID := route.Key() + "/nouns"
	list := values.NewRegion(values.RegionSpec{
		ID: listID, Title: "Nouns", Kind: values.RegionList, ViewKey: "table",
		Nav: values.NewNav("Nouns", values.NewRecordSet(nouns, l.reader)),
	})
	preview := values.NewRegion(values.RegionSpec{
		ID: route.Key() + "/preview", Title: "Preview", Kind: values.RegionList,
		ViewKey: l.settings.String("index.view", "table"),
		Follows: listID, FollowMode: values.FollowDebounced, Decorators: []string{"flag_gutter"},
	})
	return values.NewPage(values.PageSpec{
		ID: route.Key(), Title: "Explorer", Route: route, FocusID: listID,
		Regions: []values.Region{list, preview}, Warnings: warnings,
		Reader: l.reader, Settings: l.settings, Loader: l,
	}), nil
}
