package values

import (
	"maps"
	"strings"
)

// Dir is a cardinal or boundary direction.
type Dir string

const (
	DirUp     Dir = "up"
	DirDown   Dir = "down"
	DirLeft   Dir = "left"
	DirRight  Dir = "right"
	DirTop    Dir = "top"
	DirBottom Dir = "bottom"
)

// Unit specifies the stride of a Motion.
type Unit string

const (
	UnitItem     Unit = "item"
	UnitLine     Unit = "line"
	UnitHalfPage Unit = "halfPage"
	UnitPage     Unit = "page"
	UnitEdge     Unit = "edge"
)

// Window captures cursor + viewport bounds for any scrollable/navigable value object.
type Window struct {
	Cursor    int
	Offset    int
	Height    int
	Total     int
	ScrollOff int
}

// AtTop reports whether cursor is at the start (or empty).
func (w Window) AtTop() bool { return w.Total <= 0 || w.Cursor <= 0 }

// AtBottom reports whether cursor is at the end (or empty).
func (w Window) AtBottom() bool { return w.Total <= 0 || w.Cursor >= w.Total-1 }

// Motion is the first-class value object owning movement math, clamping, and edge detection.
type Motion struct {
	Direction Dir
	Unit      Unit
	Count     int
	Wrap      bool
}

// MotionResult is the pure output of applying Motion to a Window.
type MotionResult struct {
	Window  Window
	Moved   bool
	HitEdge Dir
	Facts   Map
}

// Delta computes the signed step size for viewport height.
func (m Motion) Delta(height int) int {
	count := m.Count
	if count <= 0 {
		count = 1
	}
	step := count
	switch m.Unit {
	case UnitHalfPage:
		step = max(1, height/2) * count
	case UnitPage:
		step = max(1, height) * count
	}
	switch m.Direction {
	case DirUp, DirLeft:
		return -step
	case DirDown, DirRight:
		return step
	default:
		return 0
	}
}

// Apply applies Motion to win, clamping cursor, scrolling offset, and emitting truthful Facts.
func (m Motion) Apply(win Window) MotionResult {
	axis := AxisFromWindow(win)
	if axis.IsEmpty() {
		return axis.reset().result(0, m.Direction)
	}
	next, edge := axis.MoveTo(m.targetFor(axis), m.Wrap)
	return next.result(axis.Cursor(), edge)
}

func (m Motion) targetFor(axis Axis) int {
	switch m.Direction {
	case DirTop:
		return 0
	case DirBottom:
		return axis.Total() - 1
	default:
		return axis.Cursor() + m.Delta(axis.Height())
	}
}

// Axis is an immutable cursor and viewport navigator.
type Axis struct {
	window Window
}

// AxisFromWindow constructs a navigator over a viewport descriptor.
func AxisFromWindow(win Window) Axis { return Axis{window: win} }

// Window returns the cursor and viewport descriptor.
func (a Axis) Window() Window { return a.window }

// IsEmpty reports whether the window contains no items.
func (a Axis) IsEmpty() bool { return a.Total() <= 0 }

// AtTop includes the empty window.
func (a Axis) AtTop() bool { return a.window.AtTop() }

// AtBottom includes the empty window.
func (a Axis) AtBottom() bool { return a.window.AtBottom() }

// Cursor is the current item index.
func (a Axis) Cursor() int { return a.window.Cursor }

// Offset is the first viewport index.
func (a Axis) Offset() int { return a.window.Offset }

// Height is the viewport capacity.
func (a Axis) Height() int { return a.window.Height }

// Total is the number of items.
func (a Axis) Total() int { return a.window.Total }

// JumpTop puts the cursor on the first item.
func (a Axis) JumpTop() Axis { return a.at(0) }

// JumpBottom puts the cursor on the last item.
func (a Axis) JumpBottom() Axis { return a.at(max(a.Total(), 1) - 1) }

// Move applies m and returns the new window and movement facts.
func (a Axis) Move(m Motion) MotionResult { return m.Apply(a.Window()) }

// MoveTo moves to an absolute index and reports the boundary if clamped.
func (a Axis) MoveTo(target int, wrap bool) (Axis, Dir) {
	if a.IsEmpty() {
		return a.reset(), ""
	}
	cursor, edge := a.bound(target, wrap)
	a.window.Cursor = cursor
	return a.withVisibleCursor(), edge
}

// EnsureVisible adjusts the viewport around the cursor.
func (a Axis) EnsureVisible() Axis { return a.at(a.Cursor()) }

func (a Axis) at(target int) Axis {
	next, _ := a.MoveTo(target, false)
	return next
}

func (a Axis) bound(target int, wrap bool) (int, Dir) {
	last := a.Total() - 1
	switch {
	case target < 0 && wrap:
		return last, ""
	case target < 0:
		return 0, DirTop
	case target > last && wrap:
		return 0, ""
	case target > last:
		return last, DirBottom
	default:
		return target, ""
	}
}

func (a Axis) reset() Axis {
	a.window = Window{Height: a.Height(), ScrollOff: a.window.ScrollOff}
	return a
}

func (a Axis) withVisibleCursor() Axis {
	a.window.Offset = a.visibleOffset()
	return a
}

func (a Axis) visibleOffset() int {
	height, total := a.Height(), a.Total()
	if height <= 0 || total <= height {
		return 0
	}
	off, cursor := a.Offset(), a.Cursor()
	pad := min(a.window.ScrollOff, max(0, height/2-1))
	if cursor < off+pad {
		off = max(0, cursor-pad)
	}
	if cursor >= off+height-pad {
		off = min(total-height, cursor-height+1+pad)
	}
	return max(0, min(off, total-height))
}

// VisibleRange is the half-open range of rows shown. A window with no height
// shows every item, as with an unbounded viewport.
func (a Axis) VisibleRange() (int, int) {
	total := max(0, a.Total())
	if a.Height() <= 0 {
		return 0, total
	}
	start := min(max(0, a.Offset()), total)
	return start, start + min(a.Height(), total-start)
}

// Facts returns the empty and cursor boundary states.
func (a Axis) Facts() Map {
	return Map{"empty": a.IsEmpty(), "atTop": a.AtTop(), "atBottom": a.AtBottom()}
}

func (a Axis) result(previous int, edge Dir) MotionResult {
	return MotionResult{Window: a.Window(), Moved: a.Cursor() != previous, HitEdge: edge, Facts: a.Facts()}
}

// Filter is the pure value object for live filtering state.
type Filter struct {
	Query      string
	SavedQuery string
	Field      string
	Editing    bool
}

func (f Filter) Open() Filter              { f.SavedQuery = f.Query; f.Editing = true; return f }
func (f Filter) Insert(text string) Filter { f.Query += text; return f }
func (f Filter) Accept() Filter            { f.Editing = false; return f }
func (f Filter) Cancel() Filter            { f.Query = f.SavedQuery; f.Editing = false; return f }
func (f Filter) Clear() Filter             { f.Query = ""; return f }
func (f Filter) Active() bool              { return strings.TrimSpace(f.Query) != "" }

// Backspace removes the last rune from Query.
func (f Filter) Backspace() Filter {
	runes := []rune(f.Query)
	if len(runes) > 0 {
		f.Query = string(runes[:len(runes)-1])
	}
	return f
}

// Hint is one key-hint badge emitted by HintManager, ResponderChain, or Chord.
type Hint struct {
	Key    string
	Label  string
	Target Ref
}

// HintManager allocates non-colliding key hints inside one view or modal scope.
type HintManager struct {
	used map[string]bool
	pool string
}

// NewHintManager constructs a HintManager with reserved keys pre-claimed.
func NewHintManager(reserved ...string) *HintManager {
	hm := &HintManager{used: map[string]bool{}, pool: "asdfghjklqwertyuiopzxcvbnm1234567890"}
	hm.Reserve(reserved...)
	return hm
}

// Reserve locks keys so they are never assigned.
func (h *HintManager) Reserve(keys ...string) {
	for _, k := range keys {
		h.used[strings.ToLower(k)] = true
	}
}

// Next claims the next unused single-letter hint preferring label's initial letter.
func (h *HintManager) Next(label string) string {
	for _, r := range strings.ToLower(label) {
		k := string(r)
		if strings.ContainsRune(h.pool, r) && !h.used[k] {
			h.used[k] = true
			return k
		}
	}
	for _, r := range h.pool {
		k := string(r)
		if !h.used[k] {
			h.used[k] = true
			return k
		}
	}
	return ""
}

// HintForField claims a non-colliding Hint for a Field.
func (h *HintManager) HintForField(f Field) Hint {
	label := f.Label
	if label == "" {
		label = f.Name
	}
	return Hint{Key: h.Next(label), Label: label}
}

// Crumb is one segment of a Page's breadcrumb trail.
type Crumb struct {
	Label string
	Icon  string
	Ref   *Ref
}

// Toast is a non-interactive notification rendered outside Z-index on top of all layers.
type Toast struct {
	Message string
	Tone    string // "info" | "success" | "warning" | "error"
}

// Route identifies any view + target record or collection.
type Route struct {
	View    string     `json:"view"`
	Ref     *Ref       `json:"ref,omitempty"`
	SetSpec *QuerySpec `json:"setSpec,omitempty"`
	Params  Map        `json:"params,omitempty"`
	Preview bool       `json:"preview,omitempty"`
}

// Key returns a stable string key for caching per-route ViewState.
func (r Route) Key() string {
	if r.Ref != nil && !r.Ref.IsZero() {
		return r.View + ":" + r.Ref.String()
	}
	if r.SetSpec != nil && r.SetSpec.Kind != "" {
		return r.View + ":" + r.SetSpec.Kind
	}
	if kind, ok := r.Params["kind"].(string); ok && kind != "" {
		return r.View + ":" + kind
	}
	return r.View
}

// ResourceMount represents one mounted live runtime resource (e.g. a PTY pane viewport).
type ResourceMount struct {
	Kind   string // "pty"
	PaneID string
	Width  int
	Height int
}

// Rect is a solved layout bounding box.
type Rect struct {
	X, Y, W, H int
}

// Layout holds solved node rectangles and answers spatial neighbor queries.
type Layout struct {
	rects map[string]Rect
}

// NewLayout constructs a Layout from solved rectangles (the map is cloned).
func NewLayout(rects map[string]Rect) Layout { return Layout{rects: maps.Clone(rects)} }

// Rects returns a clone of every solved rectangle.
func (l Layout) Rects() map[string]Rect { return maps.Clone(l.rects) }

// RectOf returns the solved Rect of nodeID.
func (l Layout) RectOf(nodeID string) (Rect, bool) {
	r, ok := l.rects[nodeID]
	return r, ok
}

// Neighbor finds the nearest node ID in dir among candidates inside the same Z layer.
func (l Layout) Neighbor(fromID string, dir Dir, candidates []string) (string, bool) {
	src, ok := l.rects[fromID]
	if !ok {
		return "", false
	}
	bestID := ""
	bestScore := int(^uint(0) >> 1)
	for _, id := range candidates {
		if id == fromID {
			continue
		}
		dst, ok := l.rects[id]
		if !ok {
			continue
		}
		score, match := spatialScore(src, dst, dir)
		if match && score < bestScore {
			bestScore = score
			bestID = id
		}
	}
	return bestID, bestID != ""
}

func spatialScore(src, dst Rect, dir Dir) (int, bool) {
	sx, sy := src.X+src.W/2, src.Y+src.H/2
	dx, dy := dst.X+dst.W/2, dst.Y+dst.H/2
	switch dir {
	case DirDown:
		if dst.Y < src.Y+src.H {
			return 0, false
		}
		return (dst.Y-(src.Y+src.H))*10 + absInt(dx-sx), true
	case DirUp:
		if dst.Y+dst.H > src.Y {
			return 0, false
		}
		return (src.Y-(dst.Y+dst.H))*10 + absInt(dx-sx), true
	case DirRight:
		if dst.X < src.X+src.W {
			return 0, false
		}
		return (dst.X-(src.X+src.W))*10 + absInt(dy-sy), true
	case DirLeft:
		if dst.X+dst.W > src.X {
			return 0, false
		}
		return (src.X-(dst.X+dst.W))*10 + absInt(dy-sy), true
	}
	return 0, false
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// RegionState stores ephemeral per-route scroll/cursor/filter state inside a Region.
type RegionState struct {
	Window Window
	Filter Filter
}
