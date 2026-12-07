package values

import (
	"slices"
	"strings"
)

// Surface selects the rendering output adapter.
type Surface string

const (
	SurfaceTerminal Surface = "terminal"
	SurfaceHTML     Surface = "html"
	SurfaceText     Surface = "text"
	SurfaceJSON     Surface = "json"
)

// Size is a viewport width and height in cells/columns.
type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// RenderTarget configures how rendering.Paint renders a ViewTree.
type RenderTarget struct {
	Surface Surface
	Theme   string
	Size    Size
}

// Frame is the rich result object returned by rendering.Paint(tree, target).
type Frame struct {
	surface          Surface
	output           []byte
	lines            []string
	layout           Layout
	focusID          string
	size             Size
	cursorX, cursorY int
	cursorShape      string
}

// NewFrame constructs a Frame result object.
func NewFrame(surface Surface, output []byte, layout Layout, focusID string, size Size) Frame {
	lines := strings.Split(string(output), "\n")
	return Frame{
		surface: surface,
		output:  slices.Clone(output),
		lines:   lines,
		layout:  layout,
		focusID: focusID,
		size:    size,
	}
}

func (f Frame) Surface() Surface { return f.surface }
func (f Frame) Bytes() []byte    { return slices.Clone(f.output) }
func (f Frame) String() string   { return string(f.output) }
func (f Frame) Lines() []string  { return slices.Clone(f.lines) }
func (f Frame) Layout() Layout   { return f.layout }
func (f Frame) FocusID() string  { return f.focusID }
func (f Frame) Size() Size       { return f.size }

// WithCursor returns the frame with its solved cursor in screen coordinates.
func (f Frame) WithCursor(x, y int, shape string) Frame {
	f.cursorX, f.cursorY, f.cursorShape = x, y, shape
	return f
}

// Cursor returns the solved screen cursor and shape, or hidden when absent.
func (f Frame) Cursor() (x, y int, shape string) {
	if f.cursorShape == "" {
		return 0, 0, "hidden"
	}
	return f.cursorX, f.cursorY, f.cursorShape
}

// Diff returns only the lines that changed compared to prev (or full output if surface/size changed).
func (f Frame) Diff(prev Frame) []byte {
	if prev.surface != f.surface || prev.size != f.size || len(prev.lines) != len(f.lines) {
		return f.Bytes()
	}
	var changed []string
	for i, line := range f.lines {
		if line != prev.lines[i] {
			changed = append(changed, line)
		}
	}
	return []byte(strings.Join(changed, "\n"))
}
