package values

import "slices"

// SettingsReader provides read-only access to live settings without importing internal/config.
type SettingsReader interface {
	String(key, fallback string) string
	Bool(key string, fallback bool) bool
	Int(key string, fallback int) int
}

// PageLoader resolves routes into Page aggregates.
type PageLoader interface {
	Open(route Route) (Page, error)
}

// PageSpec is the plain input DTO handed to NewPage.
type PageSpec struct {
	ID       string
	Title    string
	Layout   string
	Live     bool
	Record   Record
	Route    Route
	FocusID  string
	Regions  []Region
	Warnings []string
	Reader   GraphReader
	Settings SettingsReader
	Loader   PageLoader
}

// Page is the aggregate for one open route/tab or modal body.
type Page struct {
	id       string
	title    string
	layout   string
	live     bool
	revision int64
	record   Record
	route    Route
	focusID  string
	regions  []Region
	warnings []string
	reader   GraphReader
	settings SettingsReader
	loader   PageLoader
}

// NewPage constructs a Page from spec.
func NewPage(spec PageSpec) Page {
	rev := int64(0)
	if spec.Live && spec.Reader != nil {
		rev = spec.Reader.Rev()
	}
	return Page{
		id:       spec.ID,
		title:    spec.Title,
		layout:   spec.Layout,
		live:     spec.Live,
		revision: rev,
		record:   spec.Record,
		route:    spec.Route,
		focusID:  spec.FocusID,
		regions:  slices.Clone(spec.Regions),
		warnings: slices.Clone(spec.Warnings),
		reader:   spec.Reader,
		settings: spec.Settings,
		loader:   spec.Loader,
	}
}

func (p Page) Layout() string     { return p.layout }
func (p Page) ID() string         { return p.id }
func (p Page) Title() string      { return p.title }
func (p Page) Record() Record     { return p.record }
func (p Page) Route() Route       { return p.route }
func (p Page) FocusID() string    { return p.focusID }
func (p Page) Regions() []Region  { return slices.Clone(p.regions) }
func (p Page) Warnings() []string { return slices.Clone(p.warnings) }

// Revision reports the graph revision read to build the page.
func (p Page) Revision() int64 { return p.revision }

func (p Page) Reader() GraphReader      { return p.reader }
func (p Page) Settings() SettingsReader { return p.settings }
func (p Page) Loader() PageLoader       { return p.loader }

func (p Page) NounKind() string  { return "page" }
func (p Page) LocalMode() string { return "normal" }
func (p Page) Ref() Ref          { return Ref{Kind: "ui.page", ID: p.id} }

// withDefaultFocus focuses the first Region when nothing is focused yet.
func (p Page) withDefaultFocus() Page {
	if p.focusID == "" && len(p.regions) > 0 {
		p.focusID = p.regions[0].ID()
	}
	return p
}

// RegionByID returns the Region with id.
func (p Page) RegionByID(id string) (Region, bool) {
	for _, r := range p.regions {
		if r.ID() == id {
			return r, true
		}
	}
	return Region{}, false
}

// FocusedRegion returns the currently focused Region (defaulting to the first region).
func (p Page) FocusedRegion() (Region, bool) {
	if r, ok := p.RegionByID(p.focusID); ok {
		return r, true
	}
	if len(p.regions) > 0 {
		return p.regions[0], true
	}
	return Region{}, false
}

// FocusedPath builds the Child -> Parent chain inside this Page for actions.Evaluate.
func (p Page) FocusedPath() []Capable {
	var path []Capable
	if r, ok := p.FocusedRegion(); ok {
		if in, has := r.Input(); has {
			path = append(path, in)
		}
		if terminal, ok := p.TerminalRegion(r); ok {
			r = terminal
		}
		if r.ownsLeafFocus() || r.Kind() == RegionTerminal {
			path = append(path, r)
			if rec, hasRec := p.focusedRecord(r); hasRec {
				path = append(path, rec)
			}
		} else {
			if rec, hasRec := p.focusedRecord(r); hasRec {
				path = append(path, rec)
			}
			path = append(path, r)
		}
	} else if !p.record.Ref().IsZero() {
		path = append(path, p.record)
	}
	path = append(path, p)
	return path
}

func (p Page) focusedRecord(region Region) (Record, bool) {
	if record, ok := region.Selected(); ok {
		return record, true
	}
	if region.Kind() == RegionList || region.Kind() == RegionNav {
		return Record{}, false
	}
	if region.Follows() != "" {
		return p.FollowedRecord(region)
	}
	return p.record, !p.record.Ref().IsZero()
}

// FollowedRecord returns the sibling's current selection for a follower.
func (p Page) FollowedRecord(region Region) (Record, bool) {
	source, ok := p.RegionByID(region.Follows())
	if !ok {
		return Record{}, false
	}
	return source.Selected()
}

// DataSets returns every bound RecordSet across the page's regions.
func (p Page) DataSets() map[string]RecordSet {
	out := make(map[string]RecordSet, len(p.regions))
	for _, r := range p.regions {
		if r.Kind() == RegionList || r.Kind() == RegionNav {
			out[r.ID()] = r.Nav().VisibleItems()
		}
	}
	return out
}

// Focus returns a copy of Page with FocusID updated.
func (p Page) Focus(nodeID string) Page { p.focusID = nodeID; return p }

// FocusNextRegion cycles focus to the next Region on this Page.
func (p Page) FocusNextRegion() Page { return p.stepRegion(1) }

// FocusPrevRegion cycles focus to the previous Region on this Page.
func (p Page) FocusPrevRegion() Page { return p.stepRegion(-1) }

func (p Page) stepRegion(delta int) Page {
	if len(p.regions) <= 1 {
		return p
	}
	idx := p.focusedIndex()
	p.focusID = p.regions[(idx+delta+len(p.regions))%len(p.regions)].ID()
	return p
}

func (p Page) focusedIndex() int {
	for i, r := range p.regions {
		if r.ID() == p.focusID {
			return i
		}
	}
	return 0
}

// FocusNeighbor moves focus spatially using solved Layout geometry within this
// Page's regions, falling back to linear left/right order when unmeasured.
func (p Page) FocusNeighbor(l Layout, dir Dir) Page {
	ids := make([]string, len(p.regions))
	for i, r := range p.regions {
		ids[i] = r.ID()
	}
	if nextID, ok := l.Neighbor(p.focusID, dir, ids); ok {
		p.focusID = nextID
		return p
	}
	idx := p.focusedIndex()
	if dir == DirRight && idx+1 < len(p.regions) {
		p.focusID = p.regions[idx+1].ID()
	} else if dir == DirLeft && idx > 0 {
		p.focusID = p.regions[idx-1].ID()
	}
	return p
}

// UpdateRegion returns a copy of Page with region id transformed by fn.
func (p Page) UpdateRegion(id string, fn func(Region) Region) Page {
	next := slices.Clone(p.regions)
	for i, r := range next {
		if r.ID() == id {
			next[i] = fn(r)
			break
		}
	}
	p.regions = next
	return p
}

func (p Page) refreshRecord(prior Ref, fresh Record) Page {
	if p.record.Ref() == prior {
		p.record = fresh.InheritAncestry(p.record).InMode(p.record.LocalMode())
	}
	if p.route.Ref != nil && *p.route.Ref == prior {
		ref := fresh.Ref()
		p.route.Ref = &ref
	}
	p.regions = slices.Clone(p.regions)
	for i := range p.regions {
		p.regions[i].nav = p.regions[i].nav.refreshRecord(prior, fresh)
	}
	return p
}

// Refresh reads a live page again when its graph changes.
func (p Page) Refresh() (Page, error) {
	if !p.live || p.reader.Rev() == p.revision {
		return p, nil
	}
	next, err := p.loader.Open(p.route)
	if err != nil {
		return p, err
	}
	next = next.Focus(p.focusID)
	for _, old := range p.regions {
		next = next.UpdateRegion(old.ID(), func(fresh Region) Region { return old.refresh(fresh) })
	}
	return next.SyncCollections()
}

// Capabilities returns live Page-level actions.
func (p Page) Capabilities() []Capability {
	return []Capability{
		p.pageCap("page.focusNext", "next region", Page.FocusNextRegion),
		p.pageCap("page.focusPrev", "previous region", Page.FocusPrevRegion),
		p.focusDirCap("page.focusLeft", "focus left", DirLeft),
		p.focusDirCap("page.focusRight", "focus right", DirRight),
		p.focusDirCap("page.focusUp", "focus above", DirUp),
		p.focusDirCap("page.focusDown", "focus below", DirDown),
		{
			Name:  "page.close",
			Hint:  "close",
			Owner: p.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return rs.WithScreen(rs.Screen().Pop())
			},
		},
	}
}

func (p Page) pageCap(name, hint string, fn func(Page) Page) Capability {
	return Capability{
		Name: name, Hint: hint, Owner: p.Ref(),
		Apply: func(rs RunState, _ Args) RunState {
			s := rs.Screen()
			return rs.WithScreen(s.withTop(fn(s.Top().Page())))
		},
	}
}

func (p Page) focusDirCap(name, hint string, dir Dir) Capability {
	return Capability{
		Name: name, Hint: hint, Owner: p.Ref(),
		Apply: func(rs RunState, _ Args) RunState {
			s := rs.Screen()
			return rs.WithScreen(s.withTop(s.Top().Page().FocusNeighbor(s.Layout(), dir)))
		},
	}
}
