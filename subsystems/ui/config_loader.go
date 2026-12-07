package ui

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"ofam.dev/matomeru/subsystems/values"
)

// pageFiles holds the built-in pages, one JSON file each. They are the base
// layer a config store overlays with the user's own pages.
//
//go:embed pages/*.json
var pageFiles embed.FS

// PageFiles returns the built-in page files, one <id>.json per page.
func PageFiles() fs.FS {
	sub, err := fs.Sub(pageFiles, "pages")
	if err != nil {
		panic("subsystems/ui: " + err.Error())
	}
	return sub
}

// embeddedPages answers the built-in pages straight from their files.
type embeddedPages struct{ files fs.FS }

// EmbeddedPages returns a PageSource over the built-in page files.
func EmbeddedPages() values.PageSource { return embeddedPages{files: PageFiles()} }

func (e embeddedPages) PageConfig(id string) (values.PageConfig, bool, error) {
	b, err := fs.ReadFile(e.files, id+".json")
	if errors.Is(err, fs.ErrNotExist) {
		return values.PageConfig{}, false, nil
	}
	if err != nil {
		return values.PageConfig{}, false, fmt.Errorf("ui: page %s: %w", id, err)
	}
	var cfg values.PageConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return values.PageConfig{}, false, fmt.Errorf("ui: page %s: %w", id, err)
	}
	return cfg, true, nil
}

// pageBuild collects what one Open learns while building its regions.
type pageBuild struct {
	route    values.Route
	record   *values.Record
	warnings []string
}

// source builds the Nav a region draws, given its resolved title.
type source func(l *Loader, b *pageBuild, rc values.RegionConfig, title string) (values.Nav, error)

// sources are the collections a RegionConfig can name (values.Source*).
var sources = map[string]source{
	values.SourceNone:    func(*Loader, *pageBuild, values.RegionConfig, string) (values.Nav, error) { return values.Nav{}, nil },
	values.SourceQuery:   (*Loader).querySource,
	values.SourceRelated: (*Loader).relatedSource,
	values.SourceRecord:  (*Loader).recordSource,
	values.SourceNouns:   (*Loader).nounsSource,
	values.SourceKinds:   (*Loader).kindsSource,
	values.SourceItems:   (*Loader).itemsSource,
}

// build turns cfg into the Page route opens.
func (l *Loader) build(cfg values.PageConfig, route values.Route) (values.Page, error) {
	b := &pageBuild{route: route}
	if err := l.loadRecord(cfg, b); err != nil {
		return values.Page{}, err
	}
	regions := make([]values.Region, 0, len(cfg.Regions))
	for _, rc := range cfg.Regions {
		r, err := l.region(b, rc)
		if err != nil {
			return values.Page{}, err
		}
		regions = append(regions, r)
	}
	layout := cfg.Layout
	if cfg.LayoutSetting != "" {
		layout = l.settings.String(cfg.LayoutSetting, layout)
	}
	spec := values.PageSpec{
		Layout: layout, Live: cfg.Live,
		ID: route.Key(), Title: cfg.Title, Route: route, Regions: regions, Warnings: b.warnings,
		Reader: l.reader, Settings: l.settings, Loader: l,
	}
	if cfg.TitleFrom == "region" && len(regions) > 0 {
		spec.Title = regions[0].Title()
	}
	if len(regions) > 0 {
		spec.FocusID = regions[0].ID()
	}
	if cfg.Focus != "" {
		spec.FocusID = regionID(route, cfg.Focus)
	}
	if b.record != nil {
		spec.Record = *b.record
	}
	return values.NewPage(spec), nil
}

// loadRecord loads the route's record when a region of cfg draws it.
func (l *Loader) loadRecord(cfg values.PageConfig, b *pageBuild) error {
	for _, rc := range cfg.Regions {
		if rc.Source.From != values.SourceRecord {
			continue
		}
		if b.route.Ref == nil {
			return fmt.Errorf("ui: view %q needs a record", b.route.View)
		}
		rec, err := l.reader.Load(*b.route.Ref)
		if err != nil {
			return fmt.Errorf("ui: load %s: %w", b.route.Ref, err)
		}
		b.record = &rec
		return nil
	}
	return nil
}

func regionID(route values.Route, id string) string { return route.Key() + "/" + id }

// region builds one Region of a page from rc.
func (l *Loader) region(b *pageBuild, rc values.RegionConfig) (values.Region, error) {
	src, ok := sources[rc.Source.From]
	if !ok {
		return values.Region{}, fmt.Errorf("ui: region %q: no source %q", rc.ID, rc.Source.From)
	}
	id := rc.ID
	if id == "" {
		id = b.route.View
	}
	spec := values.RegionSpec{
		ID: regionID(b.route, id), Title: l.regionTitle(b, rc), Kind: rc.Kind,
		ViewKey: l.viewKey(b.route, rc), FollowMode: rc.FollowMode, Decorators: rc.Decorators,
		ItemMode: rc.ItemMode, FilterSubmit: values.Command{Verb: rc.FilterSubmit},
	}
	if rc.Follows != "" {
		spec.Follows = regionID(b.route, rc.Follows)
	}
	nav, err := src(l, b, rc, spec.Title)
	if err != nil {
		return values.Region{}, err
	}
	spec.Nav = nav
	l.recordContent(b, rc, &spec)
	if spec.Kind == values.RegionMarkdown && spec.Markdown == "" {
		spec.Markdown = values.Args(b.route.Params).String("markdown", "")
	}
	return values.NewRegion(spec), nil
}

// regionTitle is rc's own title, or the one its titleFrom names.
func (l *Loader) regionTitle(b *pageBuild, rc values.RegionConfig) string {
	switch rc.TitleFrom {
	case "plural":
		kind := rc.Source.Kind
		if kind == "" {
			kind = routeKind(b.route)
		}
		return l.pluralTitle(kind)
	case "record":
		if b.record != nil {
			return b.record.Title()
		}
	}
	return rc.Title
}

// viewKey is the adapter key rc draws with: the route's view, a setting's
// value, or rc's own key.
func (l *Loader) viewKey(route values.Route, rc values.RegionConfig) string {
	if rc.ViewKeyFrom == "route" {
		return route.View
	}
	if rc.ViewKeySetting != "" {
		return l.settings.String(rc.ViewKeySetting, rc.ViewKey)
	}
	return rc.ViewKey
}

// recordContent fills what a record region of a terminal or markdown kind
// draws from its record: the pane it mounts, or the Markdown it shows.
func (l *Loader) recordContent(b *pageBuild, rc values.RegionConfig, spec *values.RegionSpec) {
	if b.record == nil || rc.Source.From != values.SourceRecord {
		return
	}
	switch spec.Kind {
	case values.RegionTerminal:
		spec.PaneID = b.record.Ref().ID
	case values.RegionMarkdown:
		spec.Markdown = b.record.Field(l.settings.String("markdown.field", "body")).DisplayText()
	}
}

// itemsSource draws the records the route carries in its "items" param: a
// RecordSet or a slice of records the opener computed.
func (l *Loader) itemsSource(b *pageBuild, _ values.RegionConfig, title string) (values.Nav, error) {
	switch items := b.route.Params["items"].(type) {
	case values.RecordSet:
		return values.NewNav(title, items), nil
	case []values.Record:
		return values.NewNav(title, values.NewRecordSet(items, nil)), nil
	}
	return values.NewNav(title, values.NewRecordSet(nil, nil)), nil
}

func (l *Loader) recordSource(b *pageBuild, _ values.RegionConfig, title string) (values.Nav, error) {
	return values.NewNav(title, values.NewRecordSet([]values.Record{*b.record}, l.reader)), nil
}

// querySource draws page 1 of the route's set (or rc's fixed kind), as
// labelled groups when rc names them or the route names a field to group by.
func (l *Loader) querySource(b *pageBuild, rc values.RegionConfig, title string) (values.Nav, error) {
	set, _, err := l.querySet(b.route, rc.Source.Kind)
	if err != nil {
		return values.Nav{}, err
	}
	if len(rc.Source.Groups) > 0 {
		groups := make([]values.Group, 0, len(rc.Source.Groups))
		for _, g := range rc.Source.Groups {
			items := set
			if len(g.Related) > 0 {
				items = set.Related(g.Related...)
			}
			groups = append(groups, values.NewGroup(g.Label, items))
		}
		return values.NewGroupedNav(title, groups...), nil
	}
	if field := values.Args(b.route.Params).String(rc.Source.GroupByParam, ""); rc.Source.GroupByParam != "" && field != "" {
		return values.NewGroupedNav(title, set.GroupBy(field)...), nil
	}
	nav := values.NewNav(title, set)
	if rc.Source.QueryFilter {
		nav = nav.WithQueryFilter()
	}
	return nav, nil
}

func (l *Loader) relatedSource(b *pageBuild, rc values.RegionConfig, title string) (values.Nav, error) {
	if b.route.Ref == nil {
		return values.Nav{}, fmt.Errorf("ui: related source requires a record")
	}
	rows, err := l.reader.Related(*b.route.Ref, rc.Source.Kind)
	return values.NewNav(title, values.NewRecordSet(rows, l.reader)), err
}

// sourceKinds are the kinds a nouns or kinds source lists: the route's
// "kinds" param, else rc's own.
func sourceKinds(route values.Route, rc values.RegionConfig) []string {
	if kinds := values.Args(route.Params).Strings("kinds"); len(kinds) > 0 {
		return kinds
	}
	return rc.Source.Kinds
}

// nounsSource lists one row per kind with the count of its records (one
// COUNT(*) and a one-row page: no noun's records are loaded).
func (l *Loader) nounsSource(b *pageBuild, rc values.RegionConfig, title string) (values.Nav, error) {
	kinds := sourceKinds(b.route, rc)
	nouns := make([]values.Record, 0, len(kinds))
	for _, kind := range kinds {
		set, err := l.reader.Query(values.QuerySpec{Kind: kind, Page: values.NewPagination(1, 1)})
		if err != nil {
			b.warnings = append(b.warnings, fmt.Sprintf("ui: count %s: %v", kind, err))
		}
		nouns = append(nouns, l.nounRecord(kind, set.TotalItems()))
	}
	return values.NewNav(title, values.NewRecordSet(nouns, l.reader)), nil
}

// kindsSource lists one group per kind, each page 1 of its records.
func (l *Loader) kindsSource(b *pageBuild, rc values.RegionConfig, title string) (values.Nav, error) {
	kinds := sourceKinds(b.route, rc)
	groups := make([]values.Group, 0, len(kinds))
	for _, kind := range kinds {
		set, err := l.reader.Query(values.QuerySpec{Kind: kind, Page: &values.Pagination{}})
		if err != nil {
			b.warnings = append(b.warnings, fmt.Sprintf("ui: query %s: %v", kind, err))
			set = values.NewRecordSet(nil, l.reader)
		}
		groups = append(groups, values.NewGroup(l.pluralTitle(kind), set))
	}
	return values.NewGroupedNav(title, groups...), nil
}
