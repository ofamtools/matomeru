package values

import (
	"fmt"
	"maps"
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
func (l Layer) ExclusiveKeys() bool        { return l.z > 0 }
func (l Layer) Ref() Ref                   { return Ref{Kind: l.NounKind(), ID: l.page.ID()} }
func (l Layer) Capabilities() []Capability { return nil }

// LayerStack holds the mounted base page and its overlays in ascending Z order.
type LayerStack struct {
	layers []Layer
}

// Top returns the active layer or the zero Layer when the stack is empty.
func (s LayerStack) Top() Layer { return s.layer(s.Depth() - 1) }

// Base returns the bottom layer or the zero Layer when the stack is empty.
func (s LayerStack) Base() Layer { return s.layer(0) }

// HasOverlay reports whether a layer sits above the base.
func (s LayerStack) HasOverlay() bool { return s.Depth() > 1 }

// Depth is the number of mounted layers, including the base.
func (s LayerStack) Depth() int { return len(s.layers) }

// Layers returns a copy of the mounted layers in Z order.
func (s LayerStack) Layers() []Layer { return slices.Clone(s.layers) }

// Push mounts page above the current layers as the new top layer.
func (s LayerStack) Push(page Page) LayerStack {
	s.layers = append(s.Layers(), NewLayer(s.Depth(), page.withDefaultFocus()))
	return s
}

// Pop removes the top overlay, retaining the base when no overlay is open.
func (s LayerStack) Pop() LayerStack {
	if s.HasOverlay() {
		s.layers = slices.Clone(s.layers[:s.Depth()-1])
	}
	return s
}

// OpenTab mounts page as the new base and closes the prior base's overlays.
func (s LayerStack) OpenTab(page Page) LayerStack {
	return LayerStack{layers: []Layer{NewLayer(0, page.withDefaultFocus())}}
}

func (s LayerStack) replaceTop(page Page) LayerStack {
	if s.Depth() == 0 {
		return LayerStack{layers: []Layer{NewLayer(0, page)}}
	}
	layers := s.Layers()
	layers[s.Depth()-1] = NewLayer(s.Top().Z(), page)
	return LayerStack{layers: layers}
}

func (s LayerStack) layer(index int) Layer {
	if index < 0 || index >= s.Depth() {
		return Layer{}
	}
	return s.layers[index]
}

func (s LayerStack) refreshRecord(prior Ref, fresh Record) LayerStack {
	layers := s.Layers()
	for i, layer := range layers {
		layers[i] = NewLayer(layer.Z(), layer.Page().refreshRecord(prior, fresh))
	}
	return LayerStack{layers: layers}
}

// ToastQueue is an immutable, oldest-first queue of toast values.
type ToastQueue struct {
	items []Toast
}

// Push returns the queue with t appended.
func (q ToastQueue) Push(t Toast) ToastQueue {
	return ToastQueue{items: append(q.Active(), t)}
}

// Error returns the queue with an error toast appended for a non-nil err.
func (q ToastQueue) Error(err error) ToastQueue {
	if err == nil {
		return q
	}
	return q.Push(ErrorToast(err))
}

// ErrorToast converts err into a toast. A nil error yields the zero toast.
func ErrorToast(err error) Toast {
	if err == nil {
		return Toast{}
	}
	return Toast{Message: err.Error(), Tone: "error"}
}

// Clear returns an empty queue.
func (q ToastQueue) Clear() ToastQueue { return ToastQueue{} }

// Active returns a caller-owned snapshot.
func (q ToastQueue) Active() []Toast { return slices.Clone(q.items) }

// Empty reports whether the queue has no toasts.
func (q ToastQueue) Empty() bool { return q.Len() == 0 }

// Len returns the number of toasts.
func (q ToastQueue) Len() int { return len(q.items) }

// Dismiss returns a queue with the toast at index removed, if it exists.
func (q ToastQueue) Dismiss(index int) ToastQueue {
	if index < 0 || index >= q.Len() {
		return q
	}
	return ToastQueue{items: slices.Delete(q.Active(), index, index+1)}
}

// TabBar holds open pages and their current selection.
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

// step moves the active tab by delta, wrapping across open tabs.
func (t TabBar) step(delta int) (TabBar, Page, bool) {
	if len(t.pages) <= 1 {
		return t, Page{}, false
	}
	next := (t.active + delta + len(t.pages)) % len(t.pages)
	t.active = next
	return t, t.pages[next], true
}

func (t TabBar) refreshRecord(prior Ref, fresh Record) TabBar {
	t.pages = t.Pages()
	for i, page := range t.pages {
		t.pages[i] = page.refreshRecord(prior, fresh)
	}
	return t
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

// Push records route into history, ignoring duplicate consecutive routes.
func (j JumpList) Push(r Route) JumpList {
	if r.View == "" {
		return j
	}
	entries := slices.Clone(j.entries)
	if j.pos >= 0 && j.pos < len(entries) && entries[j.pos].Key() == r.Key() {
		return j
	}
	if j.pos >= 0 && j.pos+1 < len(entries) {
		entries = entries[:j.pos+1]
	}
	entries = append(entries, r)
	return JumpList{entries: entries, pos: len(entries) - 1}
}

// CanBack reports whether the jump list has an older route behind pos.
func (j JumpList) CanBack() bool { return j.pos > 0 && j.pos < len(j.entries) }

// CanForward reports whether the jump list has a newer route ahead of pos.
func (j JumpList) CanForward() bool { return j.pos >= 0 && j.pos+1 < len(j.entries) }

// Back moves the jump cursor one entry older and returns that route.
func (j JumpList) Back() (JumpList, Route, bool) {
	if !j.CanBack() {
		return j, Route{}, false
	}
	j.pos--
	return j, j.entries[j.pos], true
}

// Forward moves the jump cursor one entry newer and returns that route.
func (j JumpList) Forward() (JumpList, Route, bool) {
	if !j.CanForward() {
		return j, Route{}, false
	}
	j.pos++
	return j, j.entries[j.pos], true
}

// Screen is the root Z-index UI aggregate for the entire terminal at one instant.
type Screen struct {
	layers        LayerStack
	tabs          TabBar
	history       JumpList
	chord         Chord
	notifications ToastQueue
	layout        Layout
	theme         string
	size          Size
	storeRev      int64
	terminals     map[string]TerminalBuffer
}

// NewScreen mounts a base Page at Z=0.
func NewScreen(base Page, theme string, size Size) Screen {
	layers := (LayerStack{}).OpenTab(base)
	basePage := layers.Base().Page()
	return Screen{
		layers:  layers,
		tabs:    NewTabBar([]Page{basePage}, 0),
		history: (JumpList{}).Push(basePage.Route()),
		theme:   theme,
		size:    size,
	}
}

// Top returns the highest-Z layer (ALWAYS owns focus and traps input).
func (s Screen) Top() Layer { return s.layers.Top() }

func (s Screen) Ref() Ref          { return Ref{Kind: "screen", ID: "root"} }
func (s Screen) NounKind() string  { return "screen" }
func (s Screen) LocalMode() string { return "" }
func (s Screen) Capabilities() []Capability {
	if len(s.tabs.pages) <= 1 {
		return nil
	}
	return []Capability{
		{
			Name: "screen.prevTab", Hint: "previous page", Owner: s.Ref(),
			Apply: func(rs RunState, _ Args) RunState { return rs.WithScreen(rs.Screen().PrevTab()) },
		},
		{
			Name: "screen.nextTab", Hint: "next page", Owner: s.Ref(),
			Apply: func(rs RunState, _ Args) RunState { return rs.WithScreen(rs.Screen().NextTab()) },
		},
	}
}
func (s Screen) Title() string          { return s.Top().Page().Title() }
func (s Screen) Layers() []Layer        { return s.layers.Layers() }
func (s Screen) Notifications() []Toast { return s.notifications.Active() }
func (s Screen) Chord() Chord           { return s.chord }
func (s Screen) Layout() Layout         { return s.layout }
func (s Screen) Theme() string          { return s.theme }
func (s Screen) Size() Size             { return s.size }
func (s Screen) StoreRev() int64        { return s.storeRev }
func (s Screen) Tabs() TabBar           { return s.tabs }
func (s Screen) ActiveRoute() Route     { return s.Top().Page().Route() }

// ResponderPath walks from the active leaf to the shared screen and app.
// The top overlay ends ordinary key dispatch before those shared roots.
func (s Screen) ResponderPath(app Capable) []Capable {
	var path []Capable
	if s.layers.Depth() > 0 {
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
	s.layers = s.layers.Push(page)
	return s
}

// Pop closes the top Z layer (no-op when at Z=0).
func (s Screen) Pop() Screen {
	s.layers = s.layers.Pop()
	return s
}

// OpenTab activates an existing tab matching page.Route.Key() or appends a new tab at Z=0.
func (s Screen) OpenTab(page Page) Screen {
	s.layers = s.layers.OpenTab(page)
	base := s.layers.Base().Page()
	s.tabs = s.tabs.open(base)
	s.history = s.history.Push(base.Route())
	return s
}

// NextTab switches to the next open base tab without adding a jump entry.
func (s Screen) NextTab() Screen { return s.stepTab(1) }

// PrevTab switches to the previous open base tab without adding a jump entry.
func (s Screen) PrevTab() Screen { return s.stepTab(-1) }

// SelectTab activates the numbered tab and records the navigation.
func (s Screen) SelectTab(number int) Screen {
	index := number - 1
	if index < 0 || index >= len(s.tabs.pages) {
		return s
	}
	return s.OpenTab(s.tabs.pages[index])
}

func (s Screen) stepTab(delta int) Screen {
	tabs, page, ok := s.tabs.step(delta)
	if !ok {
		return s
	}
	s.tabs = tabs
	s.layers = s.layers.OpenTab(page)
	return s
}

// JumpBack moves one step older in the jump list and returns the target route.
func (s Screen) JumpBack() (Screen, Route, bool) {
	next, route, ok := s.history.Back()
	if !ok {
		return s, Route{}, false
	}
	s.history = next
	return s, route, true
}

// JumpForward moves one step newer in the jump list and returns the target route.
func (s Screen) JumpForward() (Screen, Route, bool) {
	next, route, ok := s.history.Forward()
	if !ok {
		return s, Route{}, false
	}
	s.history = next
	return s, route, true
}

// ActivateRoutePage mounts page at Z=0 and syncs TabBar without mutating JumpList.
func (s Screen) ActivateRoutePage(page Page) Screen {
	s.layers = s.layers.OpenTab(page)
	s.tabs = s.tabs.open(s.layers.Base().Page())
	return s
}

// withTop replaces the Page on the highest-Z layer (and syncs active tab when at Z=0).
func (s Screen) withTop(page Page) Screen {
	if s.layers.Depth() == 1 {
		s.tabs = s.tabs.withActivePage(page)
	}
	s.layers = s.layers.replaceTop(page)
	return s
}

// RefreshTop updates the visible live page after a graph change.
func (s Screen) RefreshTop() (Screen, error) {
	page := s.Top().Page()
	fresh, err := page.Refresh()
	if err != nil {
		return s, err
	}
	return s.withTop(fresh), nil
}

// UpdateRegion applies fn to a region on the active page tree of the top layer.
func (s Screen) UpdateRegion(id string, fn func(Region) Region) Screen {
	return s.updateContainingPage(id, func(page Page) Page { return page.UpdateRegion(id, fn) })
}

func (s Screen) updateContainingPage(id string, fn func(Page) Page) Screen {
	page, ok := s.Top().Page().updateContainingPage(id, fn)
	if !ok {
		return s
	}
	return s.withTop(page)
}

// UpdateFocusedRegion applies fn to the focused region on the top Z layer.
func (s Screen) UpdateFocusedRegion(fn func(Region) Region) Screen {
	_, region := s.Top().Page().FocusedLeaf()
	return s.UpdateRegion(region.ID(), fn)
}

// UpdateFocusedText applies fn to the focused Region's TextInput on the top Z layer.
func (s Screen) UpdateFocusedText(fn func(TextInput) TextInput) Screen {
	return s.UpdateFocusedRegion(func(cur Region) Region { return cur.UpdateInput(fn) })
}

func (s Screen) refreshRecord(prior Ref, saved SaveResult) Screen {
	fresh := saved.Record()
	s.layers = s.layers.refreshRecord(prior, fresh)
	s.tabs = s.tabs.refreshRecord(prior, fresh)
	return s.AtRev(saved.Rev())
}

func (s Screen) WithChord(c Chord) Screen { s.chord = c; return s }

func (s Screen) WithSize(size Size) Screen { s.size = size; return s }

// WithLayout retains solved geometry and updates the active region viewports.
func (s Screen) WithLayout(l Layout) Screen {
	next, _ := s.Reflow(l)
	return next
}

// Reflow applies solved viewport geometry and reports a changed projection.
func (s Screen) Reflow(l Layout) (Screen, bool) {
	s.layout = l
	if s.layers.Depth() == 0 {
		return s, false
	}
	page, changed := s.Top().Page().reflow(l)
	return s.withTop(page), changed
}

func (s Screen) AtRev(rev int64) Screen { s.storeRev = rev; return s }
func (s Screen) Notify(t Toast) Screen {
	s.notifications = s.notifications.Push(t)
	return s
}
func (s Screen) ClearToasts() Screen { s.notifications = s.notifications.Clear(); return s }

// MountedResources returns every live PTY viewport currently visible across Screen layers.
func (s Screen) MountedResources() []ResourceMount {
	var mounts []ResourceMount
	for _, layer := range s.Layers() {
		z := layer.Z()
		mounts = s.mountPage(mounts, layer.Page(), z, LayerNodePrefix(z))
	}
	return mounts
}

func (s Screen) mountPage(mounts []ResourceMount, page Page, z int, prefix string) []ResourceMount {
	for _, region := range page.Regions() {
		id := prefix + region.ID()
		if child, ok := region.InnerTabs().ActivePage(); ok {
			mounts = s.mountPage(mounts, child, z, InnerRegionPrefix(id))
		} else if mount, ok := s.mountFor(page, region, z, id+"/view"); ok {
			mounts = append(mounts, mount)
		}
	}
	return mounts
}

// LayerNodePrefix supplies the node namespace for a layer's page.
func LayerNodePrefix(z int) string { return fmt.Sprintf("z%d/", z) }

// InnerRegionPrefix supplies the node namespace for a tab host's child page.
func InnerRegionPrefix(hostNodeID string) string { return hostNodeID + "/inner/" }

// RegionNodeID supplies the structural node ID shared by layout and projection.
func RegionNodeID(z int, regionID string) string { return LayerNodePrefix(z) + regionID }

// RegionViewID names the region's content node inside its chrome.
func RegionViewID(z int, regionID string) string { return RegionNodeID(z, regionID) + "/view" }

func (s Screen) mountFor(page Page, r Region, z int, viewID string) (ResourceMount, bool) {
	terminal, ok := page.TerminalRegion(r)
	if !ok {
		return ResourceMount{}, false
	}
	rect, ok := s.layout.InnerRectOf(viewID)
	if s.layout.Solved() && (!ok || rect.W <= 0 || rect.H <= 0 || s.viewportCovered(z, rect)) {
		return ResourceMount{}, false
	}
	return ResourceMount{Kind: "pty", PaneID: terminal.PaneID(), Width: rect.W, Height: rect.H}, true
}

func (s Screen) viewportCovered(z int, viewport Rect) bool {
	for _, layer := range s.Layers() {
		if layer.Z() <= z {
			continue
		}
		overlay, ok := s.layout.RectOf(fmt.Sprintf("z%d", layer.Z()))
		if ok && overlay.X <= viewport.X && overlay.Y <= viewport.Y &&
			overlay.X+overlay.W >= viewport.X+viewport.W && overlay.Y+overlay.H >= viewport.Y+viewport.H {
			return true
		}
	}
	return false
}

// ResourceTable indexes mounted viewports by pane ID, keeping the last mount
// when a resource is shown twice.
type ResourceTable struct {
	mounts map[string]ResourceMount
}

func resourceTable(mounts []ResourceMount) ResourceTable {
	indexed := make(map[string]ResourceMount, len(mounts))
	for _, mount := range mounts {
		indexed[mount.PaneID] = mount
	}
	return ResourceTable{mounts: indexed}
}

func (t ResourceTable) get(id string) (ResourceMount, bool) {
	mount, ok := t.mounts[id]
	return mount, ok
}

func (t ResourceTable) diff(next ResourceTable) []Effect {
	var effects []Effect
	for _, id := range slices.Sorted(maps.Keys(t.mounts)) {
		prior := t.mounts[id]
		if _, mounted := next.get(id); !mounted {
			effects = append(effects, Effect{Kind: "pty.detach", PaneID: prior.PaneID})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(next.mounts)) {
		current := next.mounts[id]
		if current.Width <= 0 || current.Height <= 0 {
			continue
		}
		prior, existed := t.get(id)
		if !existed || prior.Width <= 0 || prior.Height <= 0 {
			effects = append(effects, Effect{Kind: "pty.attach", PaneID: current.PaneID, Width: current.Width, Height: current.Height})
		} else if prior.Width != current.Width || prior.Height != current.Height {
			effects = append(effects, Effect{Kind: "pty.resize", PaneID: current.PaneID, Width: current.Width, Height: current.Height})
		}
	}
	return effects
}

// ResourceDiff computes PTY attach/detach/resize Effects between prev (s) and next.
func (s Screen) ResourceDiff(next Screen) []Effect {
	return resourceTable(s.MountedResources()).diff(resourceTable(next.MountedResources()))
}

// Trail builds breadcrumbs for the active layer.
func (s Screen) Trail() []Crumb {
	top := s.Top().Page()
	out := []Crumb{{Label: top.Title()}}
	_, region := top.FocusedLeaf()
	if rec, ok := region.Selected(); ok {
		ref := rec.Ref()
		out = append(out, Crumb{Label: rec.Title(), Ref: &ref})
	}
	return out
}

// ViewInput carries data handed to any ViewAdapter in ViewRegistry.
type ViewInput struct {
	Record        *Record
	Set           *RecordSet
	Nav           *Nav
	Route         *Route
	Hints         *HintManager
	Decorators    []string
	Params        Map
	Terminal      *TerminalBuffer
	TerminalInput bool
	TerminalSize  Size
}

// FormatSummary returns a compact debug summary of Screen.
func (s Screen) FormatSummary() string {
	return fmt.Sprintf("layers=%d top=%s focus=%s rev=%d toasts=%d",
		s.layers.Depth(), s.Top().Page().ID(), s.Top().Page().FocusID(), s.StoreRev(), s.notifications.Len())
}
