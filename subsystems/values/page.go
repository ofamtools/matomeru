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
	return Page{
		id:       spec.ID,
		title:    spec.Title,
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

func (p Page) ID() string               { return p.id }
func (p Page) Title() string            { return p.title }
func (p Page) Record() Record           { return p.record }
func (p Page) Route() Route             { return p.route }
func (p Page) FocusID() string          { return p.focusID }
func (p Page) Regions() []Region        { return slices.Clone(p.regions) }
func (p Page) Warnings() []string       { return slices.Clone(p.warnings) }
func (p Page) Reader() GraphReader      { return p.reader }
func (p Page) Settings() SettingsReader { return p.settings }
func (p Page) Loader() PageLoader       { return p.loader }

func (p Page) NounKind() string  { return "page" }
func (p Page) LocalMode() string { return "normal" }
func (p Page) Ref() Ref          { return Ref{Kind: "ui.page", ID: p.id} }

// WithRecord returns a copy bound to rec.
func (p Page) WithRecord(rec Record) Page { p.record = rec; return p }

// WithWarnings returns a copy with warnings appended.
func (p Page) WithWarnings(ws ...string) Page {
	p.warnings = append(slices.Clone(p.warnings), ws...)
	return p
}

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
		path = append(path, r)
		if rec, hasRec := r.Selected(); hasRec {
			path = append(path, rec)
		}
	}
	path = append(path, p)
	return path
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
func (p Page) FocusNextRegion() Page {
	if len(p.regions) <= 1 {
		return p
	}
	idx := 0
	for i, r := range p.regions {
		if r.ID() == p.focusID {
			idx = i
			break
		}
	}
	p.focusID = p.regions[(idx+1)%len(p.regions)].ID()
	return p
}

// FocusNeighbor moves focus spatially using solved Layout geometry within this Page's regions.
func (p Page) FocusNeighbor(l Layout, dir Dir) Page {
	ids := make([]string, len(p.regions))
	for i, r := range p.regions {
		ids[i] = r.ID()
	}
	if nextID, ok := l.Neighbor(p.focusID, dir, ids); ok {
		p.focusID = nextID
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

// Capabilities returns live Page-level actions.
func (p Page) Capabilities() []Capability {
	return []Capability{
		{
			Name:  "page.focusNext",
			Hint:  "next region",
			Owner: p.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				s := rs.Screen()
				return rs.WithScreen(s.WithTop(s.Top().Page().FocusNextRegion()))
			},
		},
		{
			Name:  "page.focusDown",
			Hint:  "focus below",
			Owner: p.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				s := rs.Screen()
				return rs.WithScreen(s.WithTop(s.Top().Page().FocusNeighbor(s.Layout(), DirDown)))
			},
		},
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
