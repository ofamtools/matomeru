package terminal

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

// Cursor is a pane's hardware cursor in screen coordinates.
type Cursor struct {
	X       int  `json:"x"`
	Y       int  `json:"y"`
	Visible bool `json:"visible"`
}

// PaneStatus is what a host knows of one pane: whether its process runs,
// its size, and the state its agent hooks last reported.
type PaneStatus struct {
	PaneID    string      `json:"paneId"`
	Running   bool        `json:"running"`
	HookState string      `json:"hookState,omitempty"`
	PID       int         `json:"pid,omitempty"`
	ExitCode  int         `json:"exitCode,omitempty"`
	Title     string      `json:"title,omitempty"`
	Size      values.Size `json:"size"`
}

// ScreenSpec is the data a Client builds a ScreenBuffer from.
type ScreenSpec struct {
	PaneID     string
	Lines      []string // visible rows as plain text
	Styled     []string // visible rows with their ANSI styles
	Scrollback []string // history above the screen, oldest first
	Size       values.Size
	Cursor     Cursor
	Title      string
}

// ScreenBuffer is one read of a pane's screen.
type ScreenBuffer struct {
	paneID                    string
	lines                     []string
	styled                    []string
	scrollback                []string
	size                      values.Size
	cursor                    Cursor
	title                     string
	appCursor, bracketedPaste bool
}

// NewScreenBuffer constructs a ScreenBuffer from spec.
func NewScreenBuffer(spec ScreenSpec) ScreenBuffer {
	return ScreenBuffer{
		paneID: spec.PaneID, lines: slices.Clone(spec.Lines), styled: slices.Clone(spec.Styled),
		scrollback: slices.Clone(spec.Scrollback), size: spec.Size, cursor: spec.Cursor, title: spec.Title,
	}
}

func (b ScreenBuffer) withInputModes(appCursor, bracketedPaste bool) ScreenBuffer {
	b.appCursor, b.bracketedPaste = appCursor, bracketedPaste
	return b
}

func (b ScreenBuffer) inputModes() (appCursor, bracketedPaste bool) {
	return b.appCursor, b.bracketedPaste
}

// PaneID names the pane the buffer was read from.
func (b ScreenBuffer) PaneID() string { return b.paneID }

// Lines returns the buffer's rows as plain text.
func (b ScreenBuffer) Lines() []string { return slices.Clone(b.lines) }

// Styled returns the visible rows with their ANSI styles.
func (b ScreenBuffer) Styled() []string { return slices.Clone(b.styled) }

// Scrollback returns the history above the screen, oldest first.
func (b ScreenBuffer) Scrollback() []string { return slices.Clone(b.scrollback) }

// Size returns the pane's terminal size.
func (b ScreenBuffer) Size() values.Size { return b.size }

// Cursor returns the pane's hardware cursor.
func (b ScreenBuffer) Cursor() Cursor { return b.cursor }

// Title returns the pane's terminal title.
func (b ScreenBuffer) Title() string { return b.title }

// Text joins Lines with newlines.
func (b ScreenBuffer) Text() string { return strings.Join(b.lines, "\n") }

// Tail returns the buffer holding the last n rows of its history and screen
// together; n <= 0 keeps the buffer as it is.
func (b ScreenBuffer) Tail(n int) ScreenBuffer {
	if n <= 0 {
		return b
	}
	all := append(slices.Clone(b.scrollback), b.lines...)
	b.lines = all[max(0, len(all)-n):]
	return b
}

// Session is one attachment to a pane: the pane's operations without
// naming it again.
type Session struct {
	paneID string
	size   values.Size
	engine *engine
}

// PaneID names the attached pane.
func (s Session) PaneID() string { return s.paneID }

// Size returns the size the pane was attached at.
func (s Session) Size() values.Size { return s.size }

// Send writes keys to the pane as typed input.
func (s Session) Send(keys string) error { return s.engine.Send(s.paneID, keys) }

// Snapshot reads the pane's screen (see Terminal.Snapshot).
func (s Session) Snapshot(lines int) (ScreenBuffer, error) { return s.engine.Snapshot(s.paneID, lines) }

// Status reports the pane's status.
func (s Session) Status() (PaneStatus, error) { return s.engine.Status(s.paneID) }

// Resize sets the pane's size and returns the session at that size.
func (s Session) Resize(size values.Size) (Session, error) {
	if err := s.engine.Resize(s.paneID, size); err != nil {
		return s, err
	}
	s.size = size
	return s, nil
}

// Detach leaves the pane; its PTY keeps running in its host.
func (s Session) Detach() error { return s.engine.Detach(s.paneID) }
