package navigation

import "ofam.dev/matomeru/subsystems/values"

// Axis is an immutable cursor and viewport navigator.
type Axis struct {
	window values.Window
	engine engine
}

func newAxis(win values.Window, e engine) Axis { return Axis{window: win, engine: e} }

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

// MoveTo moves to an absolute index and reports the boundary if clamped.
func (a Axis) MoveTo(target int, wrap bool) (Axis, values.Dir) {
	return a.engine.moveTo(a.Window(), target, wrap)
}

// Move applies m and returns the new window and movement facts.
func (a Axis) Move(m values.Motion) values.MotionResult { return m.Apply(a.window) }

// EnsureVisible adjusts the viewport around the cursor.
func (a Axis) EnsureVisible() Axis { return a.at(a.Cursor()) }

func (a Axis) at(target int) Axis {
	next, _ := a.MoveTo(target, false)
	return next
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

// Window returns the cursor and viewport descriptor.
func (a Axis) Window() values.Window { return a.window }

// Facts returns the empty and cursor boundary states.
func (a Axis) Facts() values.Map {
	return values.Map{"empty": a.IsEmpty(), "atTop": a.AtTop(), "atBottom": a.AtBottom()}
}
