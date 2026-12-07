package ui

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"strings"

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

// PageAssembler resolves the subject, regions and page metadata for one route.
type PageAssembler struct {
	loader   values.PageLoader
	reader   values.GraphReader
	settings values.SettingsReader
	config   values.PageConfig
	route    values.Route
	record   *values.Record
	warnings []string
}

// source builds the Nav a region draws, given its resolved title.
type source func(*PageAssembler, values.RegionConfig, string) (values.Nav, error)

// sources are the collections a RegionConfig can name (values.Source*).
var sources = map[string]source{
	values.SourceNone:     func(*PageAssembler, values.RegionConfig, string) (values.Nav, error) { return values.Nav{}, nil },
	values.SourceQuery:    (*PageAssembler).querySource,
	values.SourceRelated:  (*PageAssembler).relatedSource,
	values.SourceRecord:   (*PageAssembler).recordSource,
	values.SourceNouns:    (*PageAssembler).nounsSource,
	values.SourceKinds:    (*PageAssembler).kindsSource,
	values.SourceItems:    (*PageAssembler).itemsSource,
	values.SourcePages:    (*PageAssembler).pagesSource,
	values.SourceProperty: (*PageAssembler).propertySource,
}

// build turns cfg into the Page route opens.
func (l *Loader) build(cfg values.PageConfig, route values.Route) (values.Page, error) {
	a := PageAssembler{
		config: cfg, route: route,
		loader: l, reader: l.reader, settings: l.settings,
	}
	return a.Assemble()
}

// Assemble loads the subject and assembles the page's regions and metadata.
func (a *PageAssembler) Assemble() (values.Page, error) {
	if err := a.LoadSubjectRecord(); err != nil {
		return values.Page{}, err
	}
	regions, err := a.AssembleRegions()
	if err != nil {
		return values.Page{}, err
	}
	return values.NewPage(a.pageSpec(regions)).SyncCollections()
}

// LoadSubjectRecord loads the route's record when any region draws it.
func (a *PageAssembler) LoadSubjectRecord() error {
	if a.config.TitleFrom == "record" && a.route.Ref != nil {
		return a.loadRouteRecord()
	}
	for _, rc := range a.config.Regions {
		if rc.Source.ForRoute(a.route).From == values.SourceRecord {
			return a.loadRouteRecord()
		}
	}
	return nil
}

func (a *PageAssembler) loadRouteRecord() error {
	if a.route.Ref == nil {
		return fmt.Errorf("ui: view %q needs a record", a.route.View)
	}
	rec, err := a.reader.Load(*a.route.Ref)
	if err != nil {
		return fmt.Errorf("ui: load %s: %w", a.route.Ref, err)
	}
	a.record = &rec
	return nil
}

// AssembleRegions builds the regions in the page's declared order.
func (a *PageAssembler) AssembleRegions() ([]values.Region, error) {
	regions := make([]values.Region, 0, len(a.config.Regions))
	for _, rc := range a.config.Regions {
		region, err := a.AssembleRegion(rc)
		if err != nil {
			return nil, err
		}
		regions = append(regions, region)
	}
	return regions, nil
}

func (a *PageAssembler) pageSpec(regions []values.Region) values.PageSpec {
	spec := values.PageSpec{
		Layout: a.resolveLayout(), SplitRatioSetting: a.config.SplitRatioSetting, Live: a.config.Live,
		ID: a.route.Key(), Title: a.ResolveTitle(regions), Route: a.route,
		Regions: regions, Warnings: a.warnings, FocusID: a.ResolveFocus(regions),
		Reader: a.reader, Settings: a.settings, Loader: a.loader,
	}
	if a.record != nil {
		spec.Record = *a.record
	}
	return spec
}

func (a *PageAssembler) resolveLayout() string {
	if a.config.LayoutSetting != "" {
		return a.settings.String(a.config.LayoutSetting, a.config.Layout)
	}
	return a.config.Layout
}

// ResolveTitle uses the configured title or takes it from the first region.
func (a *PageAssembler) ResolveTitle(regions []values.Region) string {
	if a.config.TitleFrom == "record" && a.record != nil {
		return a.record.Title()
	}
	if a.config.TitleFrom == "region" && len(regions) > 0 {
		return regions[0].Title()
	}
	return a.config.Title
}

// ResolveFocus returns the configured region or the first region's ID.
func (a *PageAssembler) ResolveFocus(regions []values.Region) string {
	if a.config.Focus != "" {
		return regionID(a.route, a.config.Focus)
	}
	if len(regions) > 0 {
		return regions[0].ID()
	}
	return ""
}

func regionID(route values.Route, id string) string { return route.Key() + "/" + id }

// AssembleRegion builds a region from its declared source and view.
func (a *PageAssembler) AssembleRegion(rc values.RegionConfig) (values.Region, error) {
	rc.Source = rc.Source.ForRoute(a.route)
	src, ok := sources[rc.Source.From]
	if !ok {
		return values.Region{}, fmt.Errorf("ui: region %q: no source %q", rc.ID, rc.Source.From)
	}
	if rc.Source.ScopeFrom != "" {
		rc.Source.ScopeFrom = regionID(a.route, rc.Source.ScopeFrom)
	}
	id := rc.ID
	if id == "" {
		id = a.route.View
	}
	spec := values.RegionSpec{
		ID: regionID(a.route, id), Title: a.regionTitle(rc), Kind: rc.Kind,
		ViewKey: a.viewKey(rc), ViewParams: rc.ViewParams, FollowMode: rc.FollowMode, Decorators: rc.Decorators, Columns: rc.Columns,
		Mode: rc.Mode, BaseMode: rc.BaseMode, ViewKeys: rc.ViewKeys, Source: rc.Source,
		InnerTabs: rc.InnerTabs, ScopeKind: rc.ScopeKind,
		ItemMode: rc.ItemMode, FilterSubmit: values.Command{Verb: rc.FilterSubmit},
	}
	if rc.Follows != "" {
		spec.Follows = regionID(a.route, rc.Follows)
	}
	if rc.TabTarget != "" {
		spec.TabTarget = regionID(a.route, rc.TabTarget)
	}
	nav, err := src(a, rc, spec.Title)
	if err != nil {
		return values.Region{}, err
	}
	if rc.Outline != nil {
		nav = nav.WithOutline(*rc.Outline)
	}
	spec.Nav = nav
	a.recordContent(rc, &spec)
	if spec.Kind == values.RegionMarkdown && spec.Markdown == "" {
		spec.Markdown = values.Args(a.route.Params).String("markdown", "")
	}
	return values.NewRegion(spec), nil
}

// pagesSource reads the registered page collection without pagination.
func (a *PageAssembler) pagesSource(_ values.RegionConfig, title string) (values.Nav, error) {
	set, err := a.reader.Query(values.QuerySpec{Kind: "page"})
	if err != nil {
		return values.Nav{}, err
	}
	rows := make([]values.Record, 0, set.Len())
	for _, rec := range set.Items() {
		cfg, err := values.DecodePageConfig(rec)
		if err == nil && cfg.CanOpenStandalone() {
			rows = append(rows, rec)
		}
	}
	return values.NewNav(title, values.NewRecordSet(rows, a.reader)), nil
}

// regionTitle is rc's own title, or the one its titleFrom names.
func (a *PageAssembler) regionTitle(rc values.RegionConfig) string {
	if param, ok := strings.CutPrefix(rc.TitleFrom, "param."); ok {
		return values.Args(a.route.Params).String(param, rc.Title)
	}
	switch rc.TitleFrom {
	case "plural":
		kind := rc.Source.Kind
		if kind == "" {
			kind = routeKind(a.route)
		}
		return a.pluralTitle(kind)
	case "record":
		if a.record != nil {
			return a.record.Title()
		}
	}
	return rc.Title
}

// viewKey is the adapter key rc draws with: the route's view, a setting's
// value, or rc's own key.
func (a *PageAssembler) viewKey(rc values.RegionConfig) string {
	if rc.ViewKeyFrom == "route" {
		return a.route.View
	}
	if rc.ViewKeySetting != "" {
		return a.settings.String(rc.ViewKeySetting, rc.ViewKey)
	}
	return rc.ViewKey
}

// recordContent fills what a record region of a terminal or markdown kind
// draws from its record: the pane it mounts, or the Markdown it shows.
func (a *PageAssembler) recordContent(rc values.RegionConfig, spec *values.RegionSpec) {
	if a.record == nil || rc.Source.From != values.SourceRecord {
		return
	}
	switch spec.Kind {
	case values.RegionTerminal:
		spec.PaneID = a.record.Ref().ID
	case values.RegionMarkdown:
		spec.Markdown = a.record.Field(a.settings.String("markdown.field", "body")).DisplayText()
	}
}

// itemsSource draws route-supplied records or the items defined in the source.
func (a *PageAssembler) itemsSource(rc values.RegionConfig, title string) (values.Nav, error) {
	switch items := a.route.Params["items"].(type) {
	case values.RecordSet:
		return values.NewNav(title, items), nil
	case []values.Record:
		return values.NewNav(title, values.NewRecordSet(items, nil)), nil
	}
	rows := make([]values.Record, 0, len(rc.Source.Items))
	for index, item := range rc.Source.Items {
		id := values.Args(item).String("id", fmt.Sprint(index+1))
		ref := values.Ref{Kind: rc.Source.Kind, ID: regionID(a.route, rc.ID+"/"+id)}
		rows = append(rows, values.NewRecord(ref, values.Schema{}, item, nil, nil))
	}
	return values.NewNav(title, values.NewRecordSet(rows, nil)), nil
}

func (a *PageAssembler) recordSource(_ values.RegionConfig, title string) (values.Nav, error) {
	return values.NewNav(title, values.NewRecordSet([]values.Record{*a.record}, a.reader)), nil
}

// querySource draws page 1 of the route's set (or rc's fixed kind), as
// labelled groups when rc names them or the route names a field to group by.
func (a *PageAssembler) querySource(rc values.RegionConfig, title string) (values.Nav, error) {
	spec := pagedQuerySpec(a.route, rc.Source.Kind)
	if rc.Source.PageSize > 0 {
		spec.Page = values.NewPagination(spec.Page.PageNumber(), rc.Source.PageSize)
	}
	if rc.Outline != nil || len(rc.Source.Groups) > 0 ||
		(rc.Source.GroupByParam != "" && values.Args(a.route.Params).String(rc.Source.GroupByParam, "") != "") {
		spec.Page = nil
	}
	if len(rc.Source.Where) != 0 {
		where := maps.Clone(rc.Source.Where)
		maps.Copy(where, spec.Where)
		spec.Where = where
	}
	set, err := a.querySet(spec)
	if err != nil {
		return values.Nav{}, err
	}
	return queryNav(set, a.route, rc.Source, title, a.reader)
}

func queryNav(set values.RecordSet, route values.Route, src values.SourceConfig, title string, reader values.GraphReader) (values.Nav, error) {
	switch {
	case len(src.Groups) > 0:
		groups, err := src.ConfiguredGroups(set, route, reader)
		return values.NewGroupedNav(title, groups...), err
	case src.GroupByParam != "":
		if field := values.Args(route.Params).String(src.GroupByParam, ""); field != "" {
			return values.NewGroupedNav(title, set.GroupBy(field)...), nil
		}
	}
	nav := values.NewNav(title, set)
	if src.QueryFilter {
		return nav.WithQueryFilter(), nil
	}
	return nav, nil
}

func (a *PageAssembler) emptySource(_ values.RegionConfig, title string) (values.Nav, error) {
	return values.NewNav(title, values.NewRecordSet(nil, a.reader)), nil
}

func (a *PageAssembler) relatedSource(rc values.RegionConfig, title string) (values.Nav, error) {
	if rc.Source.ScopeFrom != "" {
		return rc.Source.RelatedNav(title, values.Record{}, a.route, a.reader)
	}
	if rc.Follows != "" {
		return a.emptySource(rc, title)
	}
	if a.route.Ref == nil {
		return values.Nav{}, fmt.Errorf("ui: related source requires a record")
	}
	record := values.NewRecord(*a.route.Ref, values.Schema{}, nil, nil, nil)
	if len(rc.Source.ScopeFields) != 0 {
		var err error
		record, err = a.reader.Load(*a.route.Ref)
		if err != nil {
			return values.Nav{}, err
		}
	}
	return rc.Source.RelatedNav(title, record, a.route, a.reader)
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
func (a *PageAssembler) nounsSource(rc values.RegionConfig, title string) (values.Nav, error) {
	kinds := sourceKinds(a.route, rc)
	nouns := make([]values.Record, 0, len(kinds))
	for _, kind := range kinds {
		set, err := a.reader.Query(values.QuerySpec{Kind: kind, Page: values.NewPagination(1, 1)})
		if err != nil {
			a.warnings = append(a.warnings, fmt.Sprintf("ui: count %s: %v", kind, err))
		}
		nouns = append(nouns, a.nounRecord(kind, set.TotalItems()))
	}
	return values.NewNav(title, values.NewRecordSet(nouns, a.reader)), nil
}

// kindsSource lists one group per kind, each page 1 of its records.
func (a *PageAssembler) kindsSource(rc values.RegionConfig, title string) (values.Nav, error) {
	kinds := sourceKinds(a.route, rc)
	groups := make([]values.Group, 0, len(kinds))
	for _, kind := range kinds {
		spec := values.QuerySpec{Kind: kind}
		if !rc.Source.Unpaged {
			spec.Page = &values.Pagination{}
		}
		set, err := a.reader.Query(spec)
		if err != nil {
			a.warnings = append(a.warnings, fmt.Sprintf("ui: query %s: %v", kind, err))
			set = values.NewRecordSet(nil, a.reader)
		}
		groups = append(groups, values.NewGroup(a.pluralTitle(kind), set))
	}
	return values.NewGroupedNav(title, groups...), nil
}
