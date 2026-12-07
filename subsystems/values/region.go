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
	ViewKeys   []string
	Mode       string
	BaseMode   string
	Source     SourceConfig
	ViewParams Map
	ViewKey    string // adapter key in ViewRegistry ("table", "tree", "grouped", "show", "edit", "screen", "rich", "cards", "markdown")
	Follows    string // optional sibling Region ID (derives from sibling.Selected())
	FollowMode string // "" follows at once; FollowDebounced previews the selected noun's records after a pause
	Decorators []string
	Columns    []string
	Nav        Nav
	Markdown   string // static or loaded markdown content
	PaneID     string // for RegionTerminal

	InnerTabs    bool
	ScopeKind    string
	TabTarget    string
	ItemMode     string
	Input        *TextInput
	FilterSubmit Command
}

// Region is one interactive surface inside a Page (owns its own Cursor, Filter, and per-route Cache).
type Region struct {
	id             string
	title          string
	kind           RegionKind
	viewKeys       []string
	mode           string
	baseMode       string
	source         SourceConfig
	viewParams     Map
	viewKey        string
	follows        string
	decorators     []string
	columns        []string
	nav            Nav
	formField      int
	onSelect       func(RunState, Record) RunState
	input          *TextInput // non-nil when inline filter/text input is focused inside this Region
	markdownWindow Window
	markdown       string // static or loaded markdown content
	paneID         string // for RegionTerminal
	terminalPane   string
	terminalMode   string
	cache          map[string]RegionState // keyed by Route.Key() so scroll never bleeds across switches
	followRef      Ref
	followRev      int64
	followMode     string
	preview        PreviewSlot // the debounced preview this Region shows (see preview.go)

	hasInnerTabs bool
	innerTabs    TabBar
	innerScope   Ref
	scopeKind    string
	tabTarget    string
	itemMode     string
	filterSubmit Command

	markdownGeometry *ScrollGeometry
}

// NewRegion constructs a Region from spec.
func NewRegion(spec RegionSpec) Region {
	var input *TextInput
	if spec.Input != nil {
		copy := *spec.Input
		input = &copy
	}
	return Region{
		id:             spec.ID,
		title:          spec.Title,
		kind:           spec.Kind,
		viewParams:     maps.Clone(spec.ViewParams),
		viewKey:        spec.ViewKey,
		viewKeys:       slices.Clone(spec.ViewKeys),
		mode:           spec.Mode,
		baseMode:       spec.BaseMode,
		source:         spec.Source,
		follows:        spec.Follows,
		followMode:     spec.FollowMode,
		decorators:     slices.Clone(spec.Decorators),
		columns:        slices.Clone(spec.Columns),
		nav:            spec.Nav,
		markdown:       spec.Markdown,
		markdownWindow: Window{Height: 20},
		paneID:         spec.PaneID,
		hasInnerTabs:   spec.InnerTabs,
		scopeKind:      spec.ScopeKind,
		tabTarget:      spec.TabTarget,
		itemMode:       spec.ItemMode,
		filterSubmit:   spec.FilterSubmit,
		input:          input,
	}
}

func (r Region) ID() string           { return r.id }
func (r Region) Title() string        { return r.title }
func (r Region) Kind() RegionKind     { return r.kind }
func (r Region) ViewParams() Map      { return maps.Clone(r.viewParams) }
func (r Region) ViewKey() string      { return r.viewKey }
func (r Region) Follows() string      { return r.follows }
func (r Region) FollowMode() string   { return r.followMode }
func (r Region) Decorators() []string { return slices.Clone(r.decorators) }
func (r Region) Columns() []string    { return slices.Clone(r.columns) }
func (r Region) FormField() int       { return r.formField }
func (r Region) Nav() Nav             { return r.nav }
func (r Region) Markdown() string     { return r.markdown }
func (r Region) PaneID() string       { return r.paneID }

// WithInput gives this region the usual inline editor.
func (r Region) WithInput(input TextInput) Region { r.input = &input; return r }

// CloseInput returns focus to the region.
func (r Region) CloseInput() Region { r.input = nil; return r }

// WithSelection sets the action a selection surface applies on Enter.
func (r Region) WithSelection(selectRecord func(RunState, Record) RunState) Region {
	r.onSelect = selectRecord
	return r
}

// ownsLeafFocus reports whether the region itself (a form editing a field or a
// picker accepting a selection) sits at the top of the focused path ahead of
// its subject record.
func (r Region) ownsLeafFocus() bool {
	return r.kind == RegionForm || r.onSelect != nil
}

func (r Region) refresh(fresh Region) Region {
	if fresh.IsCollectionFollower() && fresh.followRef != r.followRef {
		fresh.nav, fresh.followRef, fresh.followRev = r.nav, r.followRef, r.followRev
	} else {
		fresh.nav = r.nav.refresh(fresh.nav)
	}
	if slices.Contains(fresh.viewKeys, r.viewKey) {
		fresh.viewKey = r.viewKey
	}
	fresh.input, fresh.formField, fresh.onSelect = r.input, r.formField, r.onSelect
	fresh.cache, fresh.preview = r.cache, r.preview
	fresh.markdownWindow = r.markdownWindow
	if fresh.markdown == r.markdown {
		fresh.markdownGeometry = r.markdownGeometry
	} else {
		fresh.markdownGeometry = nil
	}
	fresh = fresh.normalizeMarkdown()
	fresh.terminalPane, fresh.terminalMode = r.terminalPane, r.terminalMode
	if r.HasInnerTabs() && fresh.HasInnerTabs() {
		fresh.innerTabs, fresh.innerScope = r.InnerTabs(), r.ScopeRef()
	}
	return fresh
}

func (r Region) refreshRecord(prior Ref, fresh Record) Region {
	r.nav = r.nav.refreshRecord(prior, fresh)
	if r.HasInnerTabs() {
		r.innerTabs = r.innerTabs.refreshRecord(prior, fresh)
		if r.ScopeRef() == prior {
			r.innerScope = fresh.Ref()
		}
	}
	return r
}

// Input returns the inline TextInput when one is focused inside this Region.
func (r Region) Input() (TextInput, bool) {
	if r.input == nil {
		return TextInput{}, false
	}
	return r.input.withKeyScope(r.Ref()), true
}

// CachedState returns the remembered per-route state for routeKey.
func (r Region) CachedState(routeKey string) RegionState { return r.cache[routeKey] }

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
	if r.input != nil && r.input.IsCollectionQuery() {
		r.nav = r.nav.updateQuery(r.input.Value())
	}
	return r
}

func (r Region) cycleFilterMode() Region {
	r.nav = r.nav.CycleFilterMode()
	return r
}

func (r Region) toggleSearchMode() Region {
	r.nav = r.nav.ToggleSearchMode()
	return r
}

// Move applies m to this Region's Nav cursor.
func (r Region) Move(m Motion) Region {
	if r.kind == RegionMarkdown {
		return r.moveMarkdown(m)
	}
	r.nav, _ = r.nav.ApplyMotion(m)
	return r
}

// NextPage turns this Region's list to its next page.
func (r Region) NextPage() (Region, error) { return r.turnPage(r.nav.NextPage()) }

// PrevPage turns this Region's list to its previous page.
func (r Region) PrevPage() (Region, error) { return r.turnPage(r.nav.PrevPage()) }

// GoToPage turns this Region's list to page number (size rows to a page
// when given).
func (r Region) GoToPage(number int, size ...int) (Region, error) {
	return r.turnPage(r.nav.GoToPage(number, size...))
}

func (r Region) turnPage(nav Nav, err error) (Region, error) {
	if err == nil {
		r.nav = nav
	}
	return r, err
}

// pageCapability builds one list paging Capability bound to this Region.
func (r Region) pageCapability(name, hint string, turn func(Region, Args) (Region, error)) Capability {
	id := r.id
	return Capability{
		Name:  name,
		Hint:  hint,
		Owner: r.Ref(),
		Apply: func(rs RunState, a Args) RunState {
			var failed error
			screen := rs.Screen().UpdateRegion(id, func(cur Region) Region {
				next, err := turn(cur, a)
				failed = err
				return next
			})
			if failed != nil {
				return rs.Fail(failed)
			}
			return rs.WithScreen(screen)
		},
	}
}

// pageCapabilities returns the paging actions valid now: list.nextPage and
// list.prevPage only when the items have such a page.
func (r Region) pageCapabilities() []Capability {
	var caps []Capability
	if r.nav.HasNextPage() {
		caps = append(caps, r.pageCapability("list.nextPage", "next page", func(cur Region, _ Args) (Region, error) { return cur.NextPage() }))
	}
	if r.nav.HasPrevPage() {
		caps = append(caps, r.pageCapability("list.prevPage", "previous page", func(cur Region, _ Args) (Region, error) { return cur.PrevPage() }))
	}
	return append(caps, r.pageCapability("list.goToPage", "go to page", func(cur Region, a Args) (Region, error) {
		return cur.GoToPage(a.Int("page", 1), a.Int("size", 0))
	}))
}

// OpenFilter opens the inline filter input bound to this Region.
func (r Region) OpenFilter() Region { return r.openQuery(false) }

func (r Region) openQuery(search bool) Region {
	r.nav = r.nav.openQuery(search)
	id := r.id
	in := NewTextInput(id+".filter", "/", r.nav.queryText(), "insert",
		func(st RunState, val string) RunState {
			var submit bool
			st = st.WithScreen(st.Screen().UpdateRegion(id, func(cur Region) Region {
				submit = !cur.nav.Searching()
				cur.nav = cur.nav.acceptQuery(val)
				return cur.CloseInput()
			}))
			if submit && r.filterSubmit.Verb != "" {
				return st.Invoke(r.filterSubmit)
			}
			return st
		},
		func(st RunState) RunState {
			return st.WithScreen(st.Screen().UpdateRegion(id, Region.CancelFilter))
		},
	)
	return r.WithInput(in.forCollectionQuery())
}

// AcceptFilter commits query as the filter and closes the inline input.
func (r Region) AcceptFilter(query string) Region {
	r.nav = r.nav.acceptFilter(query)
	return r.CloseInput()
}

// CancelFilter restores the saved query and closes the inline input.
func (r Region) CancelFilter() Region {
	r.nav = r.nav.cancelQuery()
	return r.CloseInput()
}

func (r Region) openCollectionInput(label, initial string, apply func(Nav, string) Nav) Region {
	id := r.id
	in := NewTextInput(id+"/collection-input", label, initial, "insert",
		func(rs RunState, text string) RunState {
			return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region {
				cur.nav = apply(cur.nav, text)
				return cur.CloseInput()
			}))
		},
		func(rs RunState) RunState {
			return rs.WithScreen(rs.Screen().UpdateRegion(id, Region.CloseInput))
		},
	)
	return r.WithInput(in)
}

func (r Region) collectionCapability(name, hint string, apply func(Region, Args) Region) Capability {
	id := r.id
	return Capability{
		Name: name, Hint: hint, Owner: r.Ref(),
		Apply: func(rs RunState, args Args) RunState {
			return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region {
				return apply(cur, args)
			}))
		},
	}
}

func (r Region) navCapability(name, hint string, apply func(Nav) Nav) Capability {
	return r.collectionCapability(name, hint, func(cur Region, _ Args) Region {
		cur.nav = apply(cur.nav)
		return cur
	})
}

func (r Region) filterCollection(args Args) Region {
	if _, given := args["query"]; given {
		return r.AcceptFilter(args.String("query", ""))
	}
	return r.OpenFilter()
}

func (r Region) searchCollection(args Args) Region {
	if query, given := args["query"].(string); given {
		r.nav = r.nav.Search(query)
		return r
	}
	return r.openQuery(true)
}

func (r Region) groupCollection(args Args) Region {
	if field, given := args["field"].(string); given {
		r.nav = r.nav.GroupBy(field)
	} else {
		r.nav = r.nav.cycleGroup()
	}
	return r
}

func (r Region) sortCollection(args Args) Region {
	desc := args.Bool("desc", false)
	switch field, given := args["field"].(string); {
	case given:
		r.nav = r.nav.SortBy(field, desc)
	case args.Bool("toggle", false) && r.nav.SortField() != "":
		r.nav = r.nav.ReverseSort()
	default:
		return r.openCollectionInput("Sort by", r.nav.SortField(), func(nav Nav, field string) Nav {
			return nav.SortBy(field, desc)
		})
	}
	return r
}

func (r Region) collectionCapabilities() []Capability {
	return []Capability{
		r.collectionCapability("list.filter", "filter", Region.filterCollection),
		r.filterByCapability(),
		r.navCapability("list.clearFilter", "clear filters", Nav.ClearFilter),
		r.collectionCapability("list.search", "search", Region.searchCollection),
		r.navCapability("list.nextMatch", "next match", Nav.NextMatch),
		r.navCapability("list.prevMatch", "previous match", Nav.PrevMatch),
		r.navCapability("list.clearSearch", "clear search", Nav.ClearSearch),
		r.collectionCapability("list.groupBy", "group by property", Region.groupCollection),
		r.navCapability("list.clearGroup", "clear grouping", Nav.ClearGroup),
		r.collectionCapability("list.sortBy", "sort by property", Region.sortCollection),
		r.navCapability("list.reverseSort", "reverse sort", Nav.ReverseSort),
	}
}

func (r Region) NounKind() string {
	switch r.kind {
	case RegionList, RegionNav:
		return "list"
	case RegionTerminal:
		return "terminal"
	case RegionForm:
		return "form"
	default:
		return "region"
	}
}

func (r Region) LocalMode() string {
	if r.kind == RegionTerminal {
		return r.terminalLocalMode()
	}
	if r.mode != "" {
		return r.mode
	}
	return "browse"
}

// BaseMode returns the optional mode providing inherited region bindings.
func (r Region) BaseMode() string { return r.baseMode }

func (r Region) Ref() Ref { return Ref{Kind: r.NounKind(), ID: r.id} }

// Selected returns the focused Record inside this Region (for list/nav regions).
func (r Region) Selected() (Record, bool) {
	rec, ok := r.nav.Selected()
	if ok && r.itemMode != "" {
		rec = rec.InMode(r.itemMode)
	}
	return rec, ok
}

// motionCapability builds one list motion Capability bound to this Region.
func (r Region) motionCapability(name, hint string, dir Dir, unit Unit) Capability {
	id := r.id
	return Capability{
		Name:  name,
		Hint:  hint,
		Owner: r.Ref(),
		Apply: func(rs RunState, a Args) RunState {
			m := Motion{Direction: dir, Unit: unit, Count: a.Int("count", 1)}
			return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region { return cur.Move(m) }))
		},
	}
}

// Capabilities returns ONLY actions valid for this Region's current state (omits list.down at bottom!).
func (r Region) Capabilities() []Capability {
	if r.kind == RegionTerminal {
		return r.terminalCapabilities()
	}
	if r.kind == RegionForm {
		return r.formCapabilities()
	}
	caps := r.innerTabCapabilities()
	if r.kind == RegionMarkdown {
		return append(caps, r.markdownCapabilities()...)
	}
	if r.kind != RegionList && r.kind != RegionNav {
		return caps
	}
	win := r.nav.Window()
	win.Total = r.nav.VisibleItems().Len()
	if rec, ok := r.Selected(); ok && r.onSelect != nil {
		caps = append(caps, Capability{
			Name: "list.accept", Hint: "select", Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState { return r.onSelect(rs, rec) },
		})
	}
	if !win.AtBottom() {
		caps = append(caps, r.motionCapability("list.down", "down", DirDown, UnitItem))
	}
	if !win.AtTop() {
		caps = append(caps, r.motionCapability("list.up", "up", DirUp, UnitItem))
	}
	caps = append(caps, r.pageCapabilities()...)
	caps = append(caps,
		r.motionCapability("list.top", "top", DirTop, UnitEdge),
		r.motionCapability("list.bottom", "bottom", DirBottom, UnitEdge),
	)
	caps = append(caps, r.collectionCapabilities()...)
	if r.Nav().CanCollapseGroup() {
		caps = append(caps, r.navCapability("list.collapseGroup", "collapse group", Nav.CollapseGroup))
	}
	if r.Nav().HasCollapsedGroups() {
		caps = append(caps, r.navCapability("list.expandGroups", "expand groups", Nav.ExpandGroups))
	}
	caps = append(caps, r.motionCapabilities()...)
	caps = append(caps, r.findCapabilities()...)
	caps = append(caps, r.horizontalCapabilities()...)
	if len(r.viewKeys) > 1 {
		caps = append(caps, r.collectionCapability("view.cycle", "cycle view", Region.cycleView))
	}
	if r.nav.outline != nil {
		caps = append(caps, r.outlineCapabilities()...)
	}
	if r.input == nil {
		caps = append(caps, r.inputCapability())
	}
	return caps
}
