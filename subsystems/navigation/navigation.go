// Package navigation handles cursor movement, spatial focus, layers, and route history.
package navigation

import v "ofam.dev/matomeru/subsystems/values"

// Navigation constructs navigators for a window, layout, page, or route trail.
type Navigation struct {
	engine engine
}

// New builds the navigation entry point.
func New() *Navigation { return &Navigation{} }

// Axis constructs a cursor and viewport navigator.
func (n *Navigation) Axis(win v.Window) Axis { return n.engine.axis(win) }

// Grid constructs a spatial focus navigator.
func (n *Navigation) Grid(layout v.Layout) SpatialGrid { return newGrid(layout) }

// Layers mounts a base page at Z=0.
func (n *Navigation) Layers(base v.Page) LayerStack { return LayerStack{}.OpenTab(base) }

// History starts an empty route history.
func (n *Navigation) History() JumpHistory { return JumpHistory{} }

// NewAxis constructs the navigator for win.
func NewAxis(win v.Window) Axis { return New().Axis(win) }

// NewGrid constructs the navigator for layout.
func NewGrid(layout v.Layout) SpatialGrid { return New().Grid(layout) }

// NewLayers starts with base as the only mounted layer.
func NewLayers(base v.Page) LayerStack { return New().Layers(base) }

// NewHistory starts an empty route history.
func NewHistory() JumpHistory { return New().History() }

// Move applies a motion to win.
func Move(win v.Window, motion v.Motion) v.MotionResult { return NewAxis(win).Move(motion) }

// AtBottom reports whether win's cursor is at the last item or the window is empty.
func AtBottom(win v.Window) bool { return NewAxis(win).AtBottom() }

// Neighbor finds the nearest node in dir.
func Neighbor(l v.Layout, id string, dir v.Dir) (string, bool) { return NewGrid(l).Neighbor(id, dir) }

// CancelOverlay clears the pending chord and closes the top overlay, if any.
func CancelOverlay(screen v.Screen) v.Screen {
	return screen.WithChord(screen.Chord().Clear()).Pop()
}
