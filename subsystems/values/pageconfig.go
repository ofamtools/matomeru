package values

// PageConfig is one page definition as data: a JSON file under
// subsystems/ui/pages/ (built in) or <configDir>/pages/ (the user's). Every
// page, built in or added later, opens through the same loader from one of
// these; no page has Go code of its own.
type PageConfig struct {
	ID            string         `json:"id"`
	Title         string         `json:"title,omitempty"`
	TitleFrom     string         `json:"titleFrom,omitempty"` // "" | "region" (the first region's title)
	Description   string         `json:"description,omitempty"`
	Focus         string         `json:"focus,omitempty"` // region id; the first region when empty
	Layout        string         `json:"layout,omitempty"`
	LayoutSetting string         `json:"layoutSetting,omitempty"`
	Live          bool           `json:"live,omitempty"`
	Regions       []RegionConfig `json:"regions"`
}

// RegionConfig is one region of a PageConfig.
type RegionConfig struct {
	ID             string       `json:"id,omitempty"` // the route's view when empty
	Title          string       `json:"title,omitempty"`
	TitleFrom      string       `json:"titleFrom,omitempty"` // "" | "plural" | "record" | "param.<key>"
	Kind           RegionKind   `json:"kind"`
	ViewKey        string       `json:"viewKey,omitempty"`
	ViewKeySetting string       `json:"viewKeySetting,omitempty"` // a setting that overrides ViewKey
	ViewKeyFrom    string       `json:"viewKeyFrom,omitempty"`    // "" | "route" (the route's view)
	Follows        string       `json:"follows,omitempty"`        // a sibling region id
	FollowMode     string       `json:"followMode,omitempty"`
	Decorators     []string     `json:"decorators,omitempty"`
	Columns        []string     `json:"columns,omitempty"`
	ItemMode       string       `json:"itemMode,omitempty"`       // the binding mode of the region's rows
	FilterSubmit   string       `json:"onFilterSubmit,omitempty"` // a verb run after the filter is accepted
	Source         SourceConfig `json:"source,omitzero"`
}

// Source names the collection a region draws.
const (
	SourceNone    = ""        // a follower: it draws what its sibling selects
	SourceRelated = "related" // records of Kind related to the route ref
	SourceQuery   = "query"   // a page of the route's (or Kind's) records
	SourceRecord  = "record"  // the route's record
	SourceNouns   = "nouns"   // one count row per noun kind
	SourceKinds   = "kinds"   // one group per noun kind, each a page of its records
	SourceItems   = "items"   // the records the route hands over in its "items" param
)

// SourceConfig is the collection a region draws: where its records come from
// and how they are grouped.
type SourceConfig struct {
	From         string        `json:"from,omitempty"`
	Kind         string        `json:"kind,omitempty"`         // a fixed kind; the route's kind when empty
	Kinds        []string      `json:"kinds,omitempty"`        // nouns/kinds sources; the route's "kinds" param wins
	Groups       []GroupConfig `json:"groups,omitempty"`       // query source: labelled groups over the set
	QueryFilter  bool          `json:"queryFilter,omitempty"`  // filter the whole query, across pages
	GroupByParam string        `json:"groupByParam,omitempty"` // query source: a route param naming a field to group by
	Items        []Map         `json:"items,omitempty"`        // items source: rows used when the route supplies none
}

// GroupConfig is one labelled group of a query source: the queried set
// itself, or the records it relates to through Related hops.
type GroupConfig struct {
	Label   string   `json:"label"`
	Related []string `json:"related,omitempty"`
}

// PageSource answers page definitions by id (a route's view): false when it
// holds no page of that id, an error when the page's data does not parse.
type PageSource interface {
	PageConfig(id string) (PageConfig, bool, error)
}
