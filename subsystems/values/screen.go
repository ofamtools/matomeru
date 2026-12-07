package values

import (
	"fmt"
	"slices"
)

// Layer is one Z-ordered surface in Screen. Highest Z ALWAYS owns focus and traps input.
type Layer struct {
	z    int
	page Page
}

// NewLayer constructs a Layer hosting page at z.
func NewLayer(z int, page Page) Layer { return Layer{z: z, page: page} }

func (l Layer) Z() int     { return l.z }
func (l Layer) Page() Page { return l.page }

func (l Layer) NounKind() string           { return "trait.overlay" }
func (l Layer) LocalMode() string          { return "" }
func (l Layer) Ref() Ref                   { return Ref{Kind: l.NounKind(), ID: l.page.ID()} }
func (l Layer) Capabilities() []Capability { return nil }

// TabBar holds open base-layer tabs (Z=0).
type TabBar struct {
	pages  []Page
	active int
}

// NewTabBar constructs a TabBar with active selecting one of pages.
func NewTabBar(pages []Page, active int) TabBar {
	return TabBar{pages: slices.Clone(pages), active: active}
}

func (t TabBar) Pages() []Page { return slices.Clone(t.pages) }
func (t TabBar) Active() int   { return t.active }

// withActivePage replaces the active tab's Page.
func (t TabBar) withActivePage(page Page) TabBar {
	if t.active < 0 || t.active >= len(t.pages) {
		return t
	}
	pages := slices.Clone(t.pages)
	pages[t.active] = page
	t.pages = pages
	return t
}

// open activates the tab whose route key matches page (replacing it) or appends page.
func (t TabBar) open(page Page) TabBar {
	pages := slices.Clone(t.pages)
	key := page.Route().Key()
	for i, existing := range pages {
		if k := existing.Route().Key(); k != "" && k == key {
			pages[i] = page
			return TabBar{pages: pages, active: i}
		}
	}
	pages = append(pages, page)
	return TabBar{pages: pages, active: len(pages) - 1}
}

// JumpList records navigation history.
type JumpList struct {
	entries []Route
	pos     int
}

// NewJumpList constructs a JumpList positioned at pos.
func NewJumpList(entries []Route, pos int) JumpList {
	return JumpList{entries: slices.Clone(entries), pos: pos}
}

func (j JumpList) Entries() []Route { return slices.Clone(j.entries) }
func (j JumpList) Pos() int         { return j.pos }

// Push records route into history.
func (j JumpList) Push(r Route) JumpList {
	if r.View == "" {
		return j
	}
	entries := slices.Clone(j.entries)
	if j.pos >= 0 && j.pos+1 < len(entries) {
		entries = entries[:j.pos+1]
	}
	entries = append(entries, r)
	return JumpList{entries: entries, pos: len(entries) - 1}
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
	base = base.withDefaultFocus()
	return Screen{
		layers: []Layer{NewLayer(0, base)},
		tabs:   NewTabBar([]Page{base}, 0),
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

func (s Screen) Ref() Ref                   { return Ref{Kind: "screen", ID: "root"} }
func (s Screen) NounKind() string           { return "screen" }
func (s Screen) LocalMode() string          { return "" }
func (s Screen) Capabilities() []Capability { return nil }
func (s Screen) Title() string              { return s.Top().Page().Title() }
func (s Screen) Layers() []Layer            { return slices.Clone(s.layers) }
func (s Screen) Notifications() []Toast     { return slices.Clone(s.notifications) }
func (s Screen) Chord() Chord               { return s.chord }
func (s Screen) Layout() Layout             { return s.layout }
func (s Screen) Theme() string              { return s.theme }
func (s Screen) Size() Size                 { return s.size }
func (s Screen) StoreRev() int64            { return s.storeRev }
func (s Screen) Tabs() TabBar               { return s.tabs }
func (s Screen) ActiveRoute() Route         { return s.Top().Page().Route() }

// ResponderPath walks from the active leaf to app without visiting any page
// below the top layer. The screen and app are roots shared by all layers.
func (s Screen) ResponderPath(app Capable) []Capable {
	var path []Capable
	if len(s.layers) > 0 {
		top := s.Top()
		path = top.Page().FocusedPath()
		if top.Z() > 0 {
			path = append(path, top)
		}
	}
	if app == nil {
		app = appScope{}
	}
	return append(path, s, app)
}

type appScope struct{}

func (appScope) NounKind() string           { return "app" }
func (appScope) LocalMode() string          { return "" }
func (appScope) Ref() Ref                   { return Ref{Kind: "app", ID: "root"} }
func (appScope) Capabilities() []Capability { return nil }

// Push opens a modal/overlay page at Z = Top().Z + 1.
func (s Screen) Push(page Page) Screen {
	page = page.withDefaultFocus()
	nextZ := 0
	if len(s.layers) > 0 {
		nextZ = s.layers[len(s.layers)-1].Z() + 1
	}
	s.layers = append(slices.Clone(s.layers), NewLayer(nextZ, page))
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
	page = page.withDefaultFocus()
	s.history = s.history.Push(s.ActiveRoute())
	s.tabs = s.tabs.open(page)
	// Replace base Z=0 and drop modals on navigation.
	s.layers = []Layer{NewLayer(0, page)}
	return s
}

// withTop replaces the Page on the highest-Z layer (and syncs active tab when at Z=0).
func (s Screen) withTop(page Page) Screen {
	if len(s.layers) == 0 {
		s.layers = []Layer{NewLayer(0, page)}
		return s
	}
	layers := slices.Clone(s.layers)
	topIdx := len(layers) - 1
	layers[topIdx] = NewLayer(layers[topIdx].Z(), page)
	s.layers = layers
	if topIdx == 0 {
		s.tabs = s.tabs.withActivePage(page)
	}
	return s
}

// RefreshTop updates the visible live page after a graph change.
func (s Screen) RefreshTop() (Screen, error) {
	page := s.Top().Page()
	fresh, err := page.Refresh()
	if err != nil || page.revision == fresh.revision {
		return s, err
	}
	return s.withTop(fresh), nil
}

// UpdateRegion applies fn to region id on the top Z layer.
func (s Screen) UpdateRegion(id string, fn func(Region) Region) Screen {
	return s.withTop(s.Top().Page().UpdateRegion(id, fn))
}

// UpdateFocusedText applies fn to the focused Region's TextInput on the top Z layer.
func (s Screen) UpdateFocusedText(fn func(TextInput) TextInput) Screen {
	r, ok := s.Top().Page().FocusedRegion()
	if !ok {
		return s
	}
	if _, has := r.Input(); !has {
		return s
	}
	return s.UpdateRegion(r.ID(), func(cur Region) Region { return cur.UpdateInput(fn) })
}

func (s Screen) refreshRecord(prior Ref, saved SaveResult) Screen {
	fresh := saved.Record()
	s.layers = slices.Clone(s.layers)
	for i := range s.layers {
		s.layers[i].page = s.layers[i].page.refreshRecord(prior, fresh)
	}
	s.tabs.pages = slices.Clone(s.tabs.pages)
	for i := range s.tabs.pages {
		s.tabs.pages[i] = s.tabs.pages[i].refreshRecord(prior, fresh)
	}
	return s.AtRev(saved.Rev())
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
		page := layer.Page()
		for _, r := range page.Regions() {
			if m, ok := s.mountFor(page, r); ok {
				mounts = append(mounts, m)
			}
		}
	}
	return mounts
}

// mountFor resolves the PTY viewport r shows, directly or by following a sibling.
func (s Screen) mountFor(page Page, r Region) (ResourceMount, bool) {
	rect, _ := s.layout.RectOf(r.ID())
	if r.Kind() == RegionTerminal && r.PaneID() != "" {
		return ResourceMount{Kind: "pty", PaneID: r.PaneID(), Width: rect.W, Height: rect.H}, true
	}
	if r.Follows() == "" {
		return ResourceMount{}, false
	}
	src, ok := page.RegionByID(r.Follows())
	if !ok {
		return ResourceMount{}, false
	}
	if rec, ok := src.Selected(); ok && rec.Kind() == "pane" {
		return ResourceMount{Kind: "pty", PaneID: rec.Ref().ID, Width: rect.W, Height: rect.H}, true
	}
	return ResourceMount{}, false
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
	top := s.Top().Page()
	out := []Crumb{{Label: top.Title()}}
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
		len(s.layers), s.Top().Page().ID(), s.Top().Page().FocusID(), s.storeRev, len(s.notifications))
}
