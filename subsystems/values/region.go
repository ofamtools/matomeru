package values

import (
	"maps"
	"slices"
)

// RegionKind classifies the interactive view hosted in a Region.
type RegionKind string

const (
	RegionList     RegionKind = "list"
	RegionDetail   RegionKind = "detail"
	RegionNav      RegionKind = "nav"
	RegionTerminal RegionKind = "terminal"
	RegionMarkdown RegionKind = "markdown"
	RegionForm     RegionKind = "form"
)

// RegionSpec is the plain input DTO handed to NewRegion.
type RegionSpec struct {
	ID         string
	Title      string
	Kind       RegionKind
	ViewKey    string // adapter key in ViewRegistry ("table", "tree", "grouped", "show", "edit", "screen", "rich", "cards", "markdown")
	Follows    string // optional sibling Region ID (derives from sibling.Selected())
	Decorators []string
	Nav        Nav
	Markdown   string // static or loaded markdown content
	PaneID     string // for RegionTerminal
}

// Region is one interactive surface inside a Page (owns its own Cursor, Filter, and per-route Cache).
type Region struct {
	id         string
	title      string
	kind       RegionKind
	viewKey    string
	follows    string
	decorators []string
	nav        Nav
	input      *TextInput             // non-nil when inline filter/text input is focused inside this Region
	markdown   string                 // static or loaded markdown content
	paneID     string                 // for RegionTerminal
	cache      map[string]RegionState // keyed by Route.Key() so scroll never bleeds across switches
}

// NewRegion constructs a Region from spec.
func NewRegion(spec RegionSpec) Region {
	return Region{
		id:         spec.ID,
		title:      spec.Title,
		kind:       spec.Kind,
		viewKey:    spec.ViewKey,
		follows:    spec.Follows,
		decorators: slices.Clone(spec.Decorators),
		nav:        spec.Nav,
		markdown:   spec.Markdown,
		paneID:     spec.PaneID,
	}
}

func (r Region) ID() string           { return r.id }
func (r Region) Title() string        { return r.title }
func (r Region) Kind() RegionKind     { return r.kind }
func (r Region) ViewKey() string      { return r.viewKey }
func (r Region) Follows() string      { return r.follows }
func (r Region) Decorators() []string { return slices.Clone(r.decorators) }
func (r Region) Nav() Nav             { return r.nav }
func (r Region) Markdown() string     { return r.markdown }
func (r Region) PaneID() string       { return r.paneID }

// Input returns the inline TextInput when one is focused inside this Region.
func (r Region) Input() (TextInput, bool) {
	if r.input == nil {
		return TextInput{}, false
	}
	return *r.input, true
}

// CachedState returns the remembered per-route state for routeKey.
func (r Region) CachedState(routeKey string) RegionState { return r.cache[routeKey] }

func (r Region) WithViewKey(key string) Region      { r.viewKey = key; return r }
func (r Region) WithFollows(id string) Region       { r.follows = id; return r }
func (r Region) WithMarkdown(md string) Region      { r.markdown = md; return r }
func (r Region) WithPaneID(id string) Region        { r.paneID = id; return r }
func (r Region) WithNav(n Nav) Region               { r.nav = n; return r }
func (r Region) WithDecorators(ds ...string) Region { r.decorators = slices.Clone(ds); return r }

// WithCachedState remembers st for routeKey.
func (r Region) WithCachedState(routeKey string, st RegionState) Region {
	next := maps.Clone(r.cache)
	if next == nil {
		next = map[string]RegionState{}
	}
	next[routeKey] = st
	r.cache = next
	return r
}

// WithInput focuses (or, with nil, clears) an inline TextInput.
func (r Region) WithInput(in *TextInput) Region {
	if in == nil {
		r.input = nil
		return r
	}
	cp := *in
	r.input = &cp
	return r.syncFilter()
}

// UpdateInput applies fn to the inline TextInput (no-op when none) and keeps
// the Nav filter synchronized with an inline filter input.
func (r Region) UpdateInput(fn func(TextInput) TextInput) Region {
	if r.input == nil {
		return r
	}
	updated := fn(*r.input)
	r.input = &updated
	return r.syncFilter()
}

func (r Region) syncFilter() Region {
	if r.input == nil || r.input.ID() != r.filterInputID() {
		return r
	}
	r.nav = r.nav.WithFilter(Filter{
		Query:      r.input.Value(),
		SavedQuery: r.nav.Filter().SavedQuery,
		Editing:    true,
	})
	return r
}

func (r Region) filterInputID() string { return r.id + ".filter" }

// Move applies m to this Region's Nav cursor.
func (r Region) Move(m Motion) Region {
	r.nav, _ = r.nav.ApplyMotion(m)
	return r
}

// OpenFilter opens the inline filter input bound to this Region.
func (r Region) OpenFilter() Region {
	id := r.id
	r.nav = r.nav.WithFilter(r.nav.Filter().Open())
	in := NewTextInput(r.filterInputID(), "/", r.nav.Filter().Query, "insert",
		func(st RunState, val string) RunState {
			return st.WithScreen(st.Screen().UpdateRegion(id, func(rg Region) Region { return rg.AcceptFilter(val) }))
		},
		func(st RunState) RunState {
			return st.WithScreen(st.Screen().UpdateRegion(id, Region.CancelFilter))
		},
	)
	return r.WithInput(&in)
}

// AcceptFilter commits query as the filter and closes the inline input.
func (r Region) AcceptFilter(query string) Region {
	r.nav = r.nav.WithFilter(Filter{Query: query}.Accept())
	r.input = nil
	return r
}

// CancelFilter restores the saved filter and closes the inline input.
func (r Region) CancelFilter() Region {
	r.nav = r.nav.WithFilter(r.nav.Filter().Cancel())
	r.input = nil
	return r
}

func (r Region) NounKind() string {
	switch r.kind {
	case RegionList, RegionNav:
		return "list"
	case RegionTerminal:
		return "pane"
	case RegionForm:
		return "form"
	default:
		return "region"
	}
}

func (r Region) LocalMode() string {
	if r.kind == RegionTerminal {
		return "terminal"
	}
	return "browse"
}

func (r Region) Ref() Ref { return Ref{Kind: r.NounKind(), ID: r.id} }

// Selected returns the focused Record inside this Region (for list/nav regions).
func (r Region) Selected() (Record, bool) { return r.nav.Selected() }

// motionCapability builds one list motion Capability bound to this Region.
func (r Region) motionCapability(name, hint string, dir Dir, unit Unit) Capability {
	id := r.id
	return Capability{
		Name:  name,
		Hint:  hint,
		Owner: r.Ref(),
		Apply: func(rs RunState, a Args) RunState {
			m := Motion{Direction: dir, Unit: unit}
			if unit == UnitItem {
				m.Count = a.Int("count", 1)
			}
			return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region { return cur.Move(m) }))
		},
	}
}

// Capabilities returns ONLY actions valid for this Region's current state (omits list.down at bottom!).
func (r Region) Capabilities() []Capability {
	if r.kind != RegionList && r.kind != RegionNav {
		return nil
	}
	win := r.nav.Window()
	win.Total = r.nav.VisibleItems().Len()
	var caps []Capability
	if !win.AtBottom() {
		caps = append(caps, r.motionCapability("list.down", "down", DirDown, UnitItem))
	}
	if !win.AtTop() {
		caps = append(caps, r.motionCapability("list.up", "up", DirUp, UnitItem))
	}
	id := r.id
	return append(caps,
		r.motionCapability("list.top", "top", DirTop, UnitEdge),
		r.motionCapability("list.bottom", "bottom", DirBottom, UnitEdge),
		Capability{
			Name:  "list.filter",
			Hint:  "filter",
			Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return rs.WithScreen(rs.Screen().UpdateRegion(id, Region.OpenFilter))
			},
		},
	)
}
