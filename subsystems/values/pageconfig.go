package values

import (
	"encoding/json"
	"maps"
	"slices"
)

// PageConfig is one page definition as data: a JSON file under
// subsystems/ui/pages/ (built in) or <configDir>/pages/ (the user's). Every
// page, built in or added later, opens through the same loader from one of
// these; no page has Go code of its own.
type PageConfig struct {
	ID                string         `json:"id"`
	Title             string         `json:"title,omitempty"`
	TitleFrom         string         `json:"titleFrom,omitempty"` // "" | "region" (the first region's title) | "record"
	Description       string         `json:"description,omitempty"`
	Presentation      string         `json:"presentation,omitempty"` // "overlay" for pages entered with overlay context
	RouteDefaults     Map            `json:"routeDefaults,omitempty"`
	OpenWith          string         `json:"openWith,omitempty"` // verb that prepares and opens a standalone route
	Focus             string         `json:"focus,omitempty"`    // region id; the first region when empty
	Layout            string         `json:"layout,omitempty"`
	LayoutSetting     string         `json:"layoutSetting,omitempty"`
	SplitRatioSetting string         `json:"splitRatioSetting,omitempty"`
	Live              bool           `json:"live,omitempty"`
	Regions           []RegionConfig `json:"regions"`
}

// DecodePageConfig reads a registered page record through the page schema.
func DecodePageConfig(rec Record) (PageConfig, error) {
	raw, err := json.Marshal(rec.Raw())
	if err != nil {
		return PageConfig{}, err
	}
	var cfg PageConfig
	err = json.Unmarshal(raw, &cfg)
	return cfg, err
}

// ApplyRouteDefaults fills inputs the caller left unset.
func (p PageConfig) ApplyRouteDefaults(route Route) Route {
	if len(p.RouteDefaults) != 0 {
		params := maps.Clone(p.RouteDefaults)
		maps.Copy(params, route.Params)
		route.Params = params
	}
	return route
}

// CanOpenStandalone reports whether the page can be entered without context
// from a caller. Its record remains inspectable in either case.
func (p PageConfig) CanOpenStandalone() bool {
	if p.Presentation == "overlay" {
		return false
	}
	if p.OpenWith != "" {
		return true
	}
	route := p.ApplyRouteDefaults(Route{})
	for _, region := range p.Regions {
		source := region.Source.ForRoute(route)
		switch source.From {
		case SourceRecord:
			return false
		case SourceRelated:
			if region.Follows == "" && source.ScopeFrom == "" {
				return false
			}
		case SourceQuery:
			if source.Kind == "" && Args(route.Params).String("kind", "") == "" {
				return false
			}
		case SourceItems:
			if len(source.Items) == 0 {
				return false
			}
		}
	}
	return true
}

// RegionConfig is one region of a PageConfig.
type RegionConfig struct {
	ID             string         `json:"id,omitempty"` // the route's view when empty
	Title          string         `json:"title,omitempty"`
	TitleFrom      string         `json:"titleFrom,omitempty"` // "" | "plural" | "record" | "param.<key>"
	Kind           RegionKind     `json:"kind"`
	Outline        *OutlineConfig `json:"outline,omitempty"`
	ViewKeys       []string       `json:"viewKeys,omitempty"`
	BaseMode       string         `json:"baseMode,omitempty"` // a mode whose bindings this region inherits
	Mode           string         `json:"mode,omitempty"`
	ViewKey        string         `json:"viewKey,omitempty"`
	ViewParams     Map            `json:"viewParams,omitempty"`
	ViewKeySetting string         `json:"viewKeySetting,omitempty"` // a setting that overrides ViewKey
	ViewKeyFrom    string         `json:"viewKeyFrom,omitempty"`    // "" | "route" (the route's view)
	Follows        string         `json:"follows,omitempty"`        // a sibling region id
	FollowMode     string         `json:"followMode,omitempty"`
	Decorators     []string       `json:"decorators,omitempty"`
	Columns        []string       `json:"columns,omitempty"`
	ItemMode       string         `json:"itemMode,omitempty"` // the binding mode of the region's rows
	InnerTabs      bool           `json:"innerTabs,omitempty"`
	ScopeKind      string         `json:"scopeKind,omitempty"`
	TabTarget      string         `json:"tabTarget,omitempty"`
	FilterSubmit   string         `json:"onFilterSubmit,omitempty"` // a verb run after the filter is accepted
	Source         SourceConfig   `json:"source,omitzero"`
}

// OutlineConfig supplies the properties that describe a collection hierarchy.
type OutlineConfig struct {
	Parent string `json:"parent"`
	Order  string `json:"order"`
}

// Source names the collection a region draws.
const (
	SourceNone     = ""         // a follower: it draws what its sibling selects
	SourceRelated  = "related"  // records of Kind related to the route ref
	SourceQuery    = "query"    // a page of the route's (or Kind's) records
	SourceRecord   = "record"   // the route's record
	SourceNouns    = "nouns"    // one count row per noun kind
	SourceKinds    = "kinds"    // one group per noun kind, each a page of its records
	SourceItems    = "items"    // the records the route hands over in its "items" param
	SourceProperty = "property" // rows read from a list-valued record property
	SourcePages    = "pages"    // one row per registered page with a standalone entry
)

// SourceConfig is the collection a region draws: where its records come from
// and how they are grouped.
type SourceConfig struct {
	From         string        `json:"from,omitempty"`
	Kind         string        `json:"kind,omitempty"`      // a fixed kind; the route's kind when empty
	Kinds        []string      `json:"kinds,omitempty"`     // nouns/kinds sources; the route's "kinds" param wins
	Groups       []GroupConfig `json:"groups,omitempty"`    // labelled groups over the source
	ScopeFrom    string        `json:"scopeFrom,omitempty"` // sibling region supplying the current scope
	PageSize     int           `json:"pageSize,omitempty"`
	ScopeFields  []string      `json:"scopeFields,omitempty"`
	Unpaged      bool          `json:"unpaged,omitempty"`
	Selection    string        `json:"selectionProperty,omitempty"`
	SortBy       string        `json:"sortBy,omitempty"`
	Where        Map           `json:"where,omitempty"`
	Record       string        `json:"record,omitempty"`   // fixed ref for property sources
	Metadata     string        `json:"metadata,omitempty"` // catalog supplying item labels and descriptions
	Property     string        `json:"property,omitempty"`
	Fallback     string        `json:"fallbackProperty,omitempty"`
	QueryFilter  bool          `json:"queryFilter,omitempty"`  // filter the whole query, across pages
	GroupByParam string        `json:"groupByParam,omitempty"` // query source: a route param naming a field to group by
	Items        []Map         `json:"items,omitempty"`        // items source: rows used when the route supplies none
	WithoutRef   *SourceConfig `json:"withoutRef,omitempty"`   // alternative for a route with no record subject
}

// Refine applies the configured property filters and sort to resolved rows.
func (s SourceConfig) Refine(set RecordSet) RecordSet {
	set = refineWhere(set, s.Where)
	if s.SortBy != "" {
		set = set.SortBy(s.SortBy, false)
	}
	return set
}

func refineWhere(set RecordSet, where Map) RecordSet {
	for _, field := range slices.Sorted(maps.Keys(where)) {
		set = set.Where(field, where[field])
	}
	return set
}

// ForRoute resolves a source's reference-free alternative.
func (s SourceConfig) ForRoute(route Route) SourceConfig {
	if route.Ref == nil && s.WithoutRef != nil {
		return *s.WithoutRef
	}
	return s
}

// GroupConfig describes a labelled collection drawn from a set, related
// records, an independent query or declared links.
type GroupConfig struct {
	Label   string            `json:"label"`
	Related []string          `json:"related,omitempty"`
	Query   *QuerySpec        `json:"query,omitempty"`
	Items   []GroupItemConfig `json:"items,omitempty"`
	Where   Map               `json:"where,omitempty"`
	GroupBy string            `json:"groupBy,omitempty"`
}

// GroupItemConfig declares a route-bearing item in a collection.
type GroupItemConfig struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Route    Route  `json:"route"`
	ScopeRef bool   `json:"scopeRef,omitempty"`
}

// PageSource answers page definitions by id (a route's view): false when it
// holds no page of that id, an error when the page's data does not parse.
type PageSource interface {
	PageConfig(id string) (PageConfig, bool, error)
}
