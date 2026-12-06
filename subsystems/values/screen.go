package values

import (
	"fmt"
	"slices"
)

// TextInput is a leaf Capable value object owning its own local "insert" mode!
type TextInput struct {
	ID       string
	Label    string
	Value    string
	Mode     string // "insert" | "normal"
	OnSubmit func(RunState, string) RunState
	OnCancel func(RunState) RunState
}

func (t TextInput) NounKind() string  { return "text" }
func (t TextInput) LocalMode() string { return t.Mode }
func (t TextInput) Ref() Ref          { return Ref{Kind: "text", ID: t.ID} }

// Capabilities returns live text editing methods (active only when in insert mode).
func (t TextInput) Capabilities() []Capability {
	if t.Mode != "insert" {
		return nil
	}
	return []Capability{
		{
			Name:  "text.insert",
			Hint:  "type",
			Owner: t.Ref(),
			Apply: func(rs RunState, a Args) RunState {
				txt := a.String("text", "")
				return rs.WithScreen(rs.Screen.UpdateFocusedText(func(cur TextInput) TextInput {
					cur.Value += txt
					return cur
				})).WithValue("text", t.Value+txt)
			},
		},
		{
			Name:  "text.backspace",
			Hint:  "backspace",
			Owner: t.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return rs.WithScreen(rs.Screen.UpdateFocusedText(func(cur TextInput) TextInput {
					runes := []rune(cur.Value)
					if len(runes) > 0 {
						cur.Value = string(runes[:len(runes)-1])
					}
					return cur
				}))
			},
		},
		{
			Name:  "text.submit",
			Hint:  "accept",
			Owner: t.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				if t.OnSubmit != nil {
					return t.OnSubmit(rs, t.Value)
				}
				return rs
			},
		},
		{
			Name:  "text.cancel",
			Hint:  "cancel",
			Owner: t.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				if t.OnCancel != nil {
					return t.OnCancel(rs)
				}
				return rs
			},
		},
	}
}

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

// Region is one interactive surface inside a Page (owns its own Cursor, Filter, and per-route Cache).
type Region struct {
	ID         string
	Title      string
	Kind       RegionKind
	ViewKey    string // adapter key in ViewRegistry ("table", "tree", "grouped", "show", "edit", "screen", "rich", "cards", "markdown")
	Follows    string // optional sibling Region ID (derives from sibling.Selected())
	Decorators []string
	Nav        Nav
	Input      *TextInput             // non-nil when inline filter/text input is focused inside this Region
	Markdown   string                 // static or loaded markdown content
	PaneID     string                 // for RegionTerminal
	Cache      map[string]RegionState // keyed by Route.Key() so scroll never bleeds across switches
}

func (r Region) NounKind() string {
	switch r.Kind {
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
	if r.Kind == RegionTerminal {
		return "terminal"
	}
	return "browse"
}

func (r Region) Ref() Ref { return Ref{Kind: r.NounKind(), ID: r.ID} }

// Selected returns the focused Record inside this Region (for list/nav regions).
func (r Region) Selected() (Record, bool) { return r.Nav.Selected() }

// Capabilities returns ONLY actions valid for this Region's current state (omits list.down at bottom!).
func (r Region) Capabilities() []Capability {
	if r.Kind != RegionList && r.Kind != RegionNav {
		return nil
	}
	win := r.Nav.Window
	win.Total = r.Nav.VisibleItems().Len()
	var caps []Capability
	if !win.AtBottom() {
		caps = append(caps, Capability{
			Name:  "list.down",
			Hint:  "down",
			Owner: r.Ref(),
			Apply: func(rs RunState, a Args) RunState {
				m := Motion{Direction: DirDown, Unit: UnitItem, Count: a.Int("count", 1)}
				return rs.WithScreen(rs.Screen.UpdateRegion(r.ID, func(cur Region) Region {
					cur.Nav, _ = cur.Nav.ApplyMotion(m)
					return cur
				}))
			},
		})
	}
	if !win.AtTop() {
		caps = append(caps, Capability{
			Name:  "list.up",
			Hint:  "up",
			Owner: r.Ref(),
			Apply: func(rs RunState, a Args) RunState {
				m := Motion{Direction: DirUp, Unit: UnitItem, Count: a.Int("count", 1)}
				return rs.WithScreen(rs.Screen.UpdateRegion(r.ID, func(cur Region) Region {
					cur.Nav, _ = cur.Nav.ApplyMotion(m)
					return cur
				}))
			},
		})
	}
	caps = append(caps,
		Capability{
			Name:  "list.top",
			Hint:  "top",
			Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				m := Motion{Direction: DirTop, Unit: UnitEdge}
				return rs.WithScreen(rs.Screen.UpdateRegion(r.ID, func(cur Region) Region {
					cur.Nav, _ = cur.Nav.ApplyMotion(m)
					return cur
				}))
			},
		},
		Capability{
			Name:  "list.bottom",
			Hint:  "bottom",
			Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				m := Motion{Direction: DirBottom, Unit: UnitEdge}
				return rs.WithScreen(rs.Screen.UpdateRegion(r.ID, func(cur Region) Region {
					cur.Nav, _ = cur.Nav.ApplyMotion(m)
					return cur
				}))
			},
		},
		Capability{
			Name:  "list.filter",
			Hint:  "filter",
			Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return rs.WithScreen(rs.Screen.UpdateRegion(r.ID, func(cur Region) Region {
					cur.Nav = cur.Nav.WithFilter(cur.Nav.Filter.Open())
					cur.Input = &TextInput{
						ID:    cur.ID + ".filter",
						Label: "/",
						Value: cur.Nav.Filter.Query,
						Mode:  "insert",
						OnSubmit: func(st RunState, val string) RunState {
							return st.WithScreen(st.Screen.UpdateRegion(r.ID, func(rg Region) Region {
								rg.Nav = rg.Nav.WithFilter(Filter{Query: val}.Accept())
								rg.Input = nil
								return rg
							}))
						},
						OnCancel: func(st RunState) RunState {
							return st.WithScreen(st.Screen.UpdateRegion(r.ID, func(rg Region) Region {
								rg.Nav = rg.Nav.WithFilter(rg.Nav.Filter.Cancel())
								rg.Input = nil
								return rg
							}))
						},
					}
					return cur
				}))
			},
		},
	)
	return caps
}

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

// Page is the aggregate for one open route/tab or modal body.
type Page struct {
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

func (p Page) NounKind() string  { return "page" }
func (p Page) LocalMode() string { return "normal" }
func (p Page) Ref() Ref          { return Ref{Kind: "ui.page", ID: p.ID} }

// RegionByID returns the Region with id.
func (p Page) RegionByID(id string) (Region, bool) {
	for _, r := range p.Regions {
		if r.ID == id {
			return r, true
		}
	}
	return Region{}, false
}

// FocusedRegion returns the currently focused Region (defaulting to the first region).
func (p Page) FocusedRegion() (Region, bool) {
	if r, ok := p.RegionByID(p.FocusID); ok {
		return r, true
	}
	if len(p.Regions) > 0 {
		return p.Regions[0], true
	}
	return Region{}, false
}

// FocusedPath builds the Child -> Parent chain inside this Page for actions.Evaluate.
func (p Page) FocusedPath() []Capable {
	var path []Capable
	if r, ok := p.FocusedRegion(); ok {
		if r.Input != nil {
			path = append(path, *r.Input)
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
	out := make(map[string]RecordSet, len(p.Regions))
	for _, r := range p.Regions {
		if r.Kind == RegionList || r.Kind == RegionNav {
			out[r.ID] = r.Nav.VisibleItems()
		}
	}
	return out
}

// Focus returns a copy of Page with FocusID updated.
func (p Page) Focus(nodeID string) Page { p.FocusID = nodeID; return p }

// FocusNextRegion cycles focus to the next Region on this Page.
func (p Page) FocusNextRegion() Page {
	if len(p.Regions) <= 1 {
		return p
	}
	idx := 0
	for i, r := range p.Regions {
		if r.ID == p.FocusID {
			idx = i
			break
		}
	}
	p.FocusID = p.Regions[(idx+1)%len(p.Regions)].ID
	return p
}

// FocusNeighbor moves focus spatially using solved Layout geometry within this Page's regions.
func (p Page) FocusNeighbor(l Layout, dir Dir) Page {
	ids := make([]string, len(p.Regions))
	for i, r := range p.Regions {
		ids[i] = r.ID
	}
	if nextID, ok := l.Neighbor(p.FocusID, dir, ids); ok {
		p.FocusID = nextID
	}
	return p
}

// UpdateRegion returns a copy of Page with region id transformed by fn.
func (p Page) UpdateRegion(id string, fn func(Region) Region) Page {
	next := slices.Clone(p.Regions)
	for i, r := range next {
		if r.ID == id {
			updated := fn(r)
			// Keep Filter synchronized when inline filter input text changes.
			if updated.Input != nil && updated.Input.ID == updated.ID+".filter" {
				updated.Nav = updated.Nav.WithFilter(Filter{
					Query:      updated.Input.Value,
					SavedQuery: updated.Nav.Filter.SavedQuery,
					Editing:    true,
				})
			}
			next[i] = updated
			break
		}
	}
	p.Regions = next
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
				return rs.WithScreen(rs.Screen.WithTop(rs.Screen.Top().Page.FocusNextRegion()))
			},
		},
		{
			Name:  "page.focusDown",
			Hint:  "focus below",
			Owner: p.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				top := rs.Screen.Top().Page
				return rs.WithScreen(rs.Screen.WithTop(top.FocusNeighbor(rs.Screen.Layout(), DirDown)))
			},
		},
		{
			Name:  "page.close",
			Hint:  "close",
			Owner: p.Ref(),
			Apply: func(rs RunState, _ Args) RunState {
				return rs.WithScreen(rs.Screen.Pop())
			},
		},
	}
}

// Layer is one Z-ordered surface in Screen. Highest Z ALWAYS owns focus and traps input.
type Layer struct {
	Z    int
	Page Page
}

// TabBar holds open base-layer tabs (Z=0).
type TabBar struct {
	Pages  []Page
	Active int
}

// JumpList records navigation history.
type JumpList struct {
	Entries []Route
	Pos     int
}

// Push records route into history.
func (j JumpList) Push(r Route) JumpList {
	if r.View == "" {
		return j
	}
	entries := slices.Clone(j.Entries)
	if j.Pos >= 0 && j.Pos+1 < len(entries) {
		entries = entries[:j.Pos+1]
	}
	entries = append(entries, r)
	return JumpList{Entries: entries, Pos: len(entries) - 1}
}

// Screen is the root Z-index UI aggregate for the entire terminal at one instant.
type Screen struct {
	layers        []Layer
	tabs          TabBar
	history       JumpList
	chord         Chord
	notifications []Toast
	layout        Layout
	theme         string
	size          Size
	storeRev      int64
}

// NewScreen mounts a base Page at Z=0.
func NewScreen(base Page, theme string, size Size) Screen {
	if base.FocusID == "" && len(base.Regions) > 0 {
		base.FocusID = base.Regions[0].ID
	}
	return Screen{
		layers: []Layer{{Z: 0, Page: base}},
		tabs:   TabBar{Pages: []Page{base}, Active: 0},
		theme:  theme,
		size:   size,
	}
}

// Top returns the highest-Z layer (ALWAYS owns focus and traps input).
func (s Screen) Top() Layer {
	if len(s.layers) == 0 {
		return Layer{}
	}
	return s.layers[len(s.layers)-1]
}

func (s Screen) Layers() []Layer        { return slices.Clone(s.layers) }
func (s Screen) Notifications() []Toast { return slices.Clone(s.notifications) }
func (s Screen) Chord() Chord           { return s.chord }
func (s Screen) Layout() Layout         { return s.layout }
func (s Screen) Theme() string          { return s.theme }
func (s Screen) Size() Size             { return s.size }
func (s Screen) StoreRev() int64        { return s.storeRev }
func (s Screen) Tabs() TabBar           { return s.tabs }
func (s Screen) ActiveRoute() Route     { return s.Top().Page.Route }

// Push opens a modal/overlay page at Z = Top().Z + 1.
func (s Screen) Push(page Page) Screen {
	if page.FocusID == "" && len(page.Regions) > 0 {
		page.FocusID = page.Regions[0].ID
	}
	nextZ := 0
	if len(s.layers) > 0 {
		nextZ = s.layers[len(s.layers)-1].Z + 1
	}
	s.layers = append(slices.Clone(s.layers), Layer{Z: nextZ, Page: page})
	return s
}

// Pop closes the top Z layer (no-op when at Z=0).
func (s Screen) Pop() Screen {
	if len(s.layers) <= 1 {
		return s
	}
	s.layers = slices.Clone(s.layers[:len(s.layers)-1])
	return s
}

// OpenTab activates an existing tab matching page.Route.Key() or appends a new tab at Z=0.
func (s Screen) OpenTab(page Page) Screen {
	if page.FocusID == "" && len(page.Regions) > 0 {
		page.FocusID = page.Regions[0].ID
	}
	s.history = s.history.Push(s.ActiveRoute())
	tabs := slices.Clone(s.tabs.Pages)
	idx := -1
	for i, existing := range tabs {
		if existing.Route.Key() != "" && existing.Route.Key() == page.Route.Key() {
			idx = i
			tabs[i] = page
			break
		}
	}
	if idx < 0 {
		tabs = append(tabs, page)
		idx = len(tabs) - 1
	}
	s.tabs = TabBar{Pages: tabs, Active: idx}
	// Replace base Z=0 and drop modals on navigation.
	s.layers = []Layer{{Z: 0, Page: page}}
	return s
}

// WithTop replaces the Page on the highest-Z layer (and syncs active tab when at Z=0).
func (s Screen) WithTop(page Page) Screen {
	if len(s.layers) == 0 {
		s.layers = []Layer{{Z: 0, Page: page}}
		return s
	}
	layers := slices.Clone(s.layers)
	topIdx := len(layers) - 1
	layers[topIdx].Page = page
	s.layers = layers
	if topIdx == 0 && s.tabs.Active >= 0 && s.tabs.Active < len(s.tabs.Pages) {
		tabs := slices.Clone(s.tabs.Pages)
		tabs[s.tabs.Active] = page
		s.tabs.Pages = tabs
	}
	return s
}

// UpdateRegion applies fn to region id on the top Z layer.
func (s Screen) UpdateRegion(id string, fn func(Region) Region) Screen {
	return s.WithTop(s.Top().Page.UpdateRegion(id, fn))
}

// UpdateFocusedText applies fn to the focused Region's TextInput on the top Z layer.
func (s Screen) UpdateFocusedText(fn func(TextInput) TextInput) Screen {
	r, ok := s.Top().Page.FocusedRegion()
	if !ok || r.Input == nil {
		return s
	}
	return s.UpdateRegion(r.ID, func(cur Region) Region {
		if cur.Input != nil {
			updated := fn(*cur.Input)
			cur.Input = &updated
		}
		return cur
	})
}

func (s Screen) WithChord(c Chord) Screen   { s.chord = c; return s }
func (s Screen) WithLayout(l Layout) Screen { s.layout = l; return s }
func (s Screen) AtRev(rev int64) Screen     { s.storeRev = rev; return s }
func (s Screen) Notify(t Toast) Screen {
	s.notifications = append(slices.Clone(s.notifications), t)
	return s
}
func (s Screen) ClearToasts() Screen { s.notifications = nil; return s }

// MountedResources returns every live PTY viewport currently visible across Screen layers.
func (s Screen) MountedResources() []ResourceMount {
	var mounts []ResourceMount
	for _, layer := range s.layers {
		for _, r := range layer.Page.Regions {
			if r.Kind == RegionTerminal && r.PaneID != "" {
				rect, _ := s.layout.RectOf(r.ID)
				mounts = append(mounts, ResourceMount{Kind: "pty", PaneID: r.PaneID, Width: rect.W, Height: rect.H})
				continue
			}
			if r.Follows != "" {
				if src, ok := layer.Page.RegionByID(r.Follows); ok {
					if rec, ok := src.Selected(); ok && rec.Kind() == "pane" {
						rect, _ := s.layout.RectOf(r.ID)
						mounts = append(mounts, ResourceMount{Kind: "pty", PaneID: rec.Ref().ID, Width: rect.W, Height: rect.H})
					}
				}
			}
		}
	}
	return mounts
}

// ResourceDiff computes PTY attach/detach/resize Effects between prev (s) and next.
func (s Screen) ResourceDiff(next Screen) []Effect {
	prevMap := map[string]ResourceMount{}
	for _, m := range s.MountedResources() {
		prevMap[m.PaneID] = m
	}
	nextMap := map[string]ResourceMount{}
	for _, m := range next.MountedResources() {
		nextMap[m.PaneID] = m
	}
	var fx []Effect
	for id, prev := range prevMap {
		if _, stillMounted := nextMap[id]; !stillMounted {
			fx = append(fx, Effect{Kind: "pty.detach", PaneID: prev.PaneID})
		}
	}
	for id, cur := range nextMap {
		prev, existed := prevMap[id]
		if !existed {
			fx = append(fx, Effect{Kind: "pty.attach", PaneID: cur.PaneID, Width: cur.Width, Height: cur.Height})
		} else if prev.Width != cur.Width || prev.Height != cur.Height {
			fx = append(fx, Effect{Kind: "pty.resize", PaneID: cur.PaneID, Width: cur.Width, Height: cur.Height})
		}
	}
	return fx
}

// Trail builds breadcrumbs for the active layer.
func (s Screen) Trail() []Crumb {
	top := s.Top().Page
	out := []Crumb{{Label: top.Title}}
	if r, ok := top.FocusedRegion(); ok {
		if rec, ok := r.Selected(); ok {
			ref := rec.Ref()
			out = append(out, Crumb{Label: rec.Title(), Ref: &ref})
		}
	}
	return out
}

// ViewInput carries data handed to any ViewAdapter in ViewRegistry.
type ViewInput struct {
	Record     *Record
	Set        *RecordSet
	Nav        *Nav
	Route      *Route
	Hints      *HintManager
	Decorators []string
	Params     Map
}

// FormatSummary returns a compact debug summary of Screen.
func (s Screen) FormatSummary() string {
	return fmt.Sprintf("layers=%d top=%s focus=%s rev=%d toasts=%d",
		len(s.layers), s.Top().Page.ID, s.Top().Page.FocusID, s.storeRev, len(s.notifications))
}
