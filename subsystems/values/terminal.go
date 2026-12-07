package values

import (
	"maps"
	"slices"
	"strings"
)

const (
	// TerminalBrowseMode is the terminal viewport's navigation mode.
	TerminalBrowseMode = "terminal-browse"
	// TerminalInputMode forwards unclaimed keys to the pane.
	TerminalInputMode = "terminal"
	// TerminalLeaderMode handles a chord after the terminal leader.
	TerminalLeaderMode = "terminal-leader"
)

// TerminalBuffer is an immutable PTY frame and its local scroll position.
type TerminalBuffer struct {
	paneID     string
	lines      []string
	styled     []string
	scrollback []string
	size       Size
	x, y       int
	visible    bool
	title      string
	running    bool
	hookState  string
	offset     int
	errorText  string
}

func NewTerminalBuffer(paneID string, lines, styled, scrollback []string, size Size) TerminalBuffer {
	return TerminalBuffer{
		paneID: paneID, size: size, lines: slices.Clone(lines),
		styled: slices.Clone(styled), scrollback: slices.Clone(scrollback),
	}
}

func (b TerminalBuffer) PaneID() string                   { return b.paneID }
func (b TerminalBuffer) Lines() []string                  { return slices.Clone(b.lines) }
func (b TerminalBuffer) Styled() []string                 { return slices.Clone(b.styled) }
func (b TerminalBuffer) Scrollback() []string             { return slices.Clone(b.scrollback) }
func (b TerminalBuffer) Size() Size                       { return b.size }
func (b TerminalBuffer) Cursor() (x, y int, visible bool) { return b.x, b.y, b.visible }
func (b TerminalBuffer) Title() string                    { return b.title }
func (b TerminalBuffer) Running() bool                    { return b.running }
func (b TerminalBuffer) HookState() string                { return b.hookState }
func (b TerminalBuffer) ScrollOffset() int                { return b.offset }
func (b TerminalBuffer) Error() string                    { return b.errorText }

func (b TerminalBuffer) WithCursor(x, y int, visible bool) TerminalBuffer {
	b.x, b.y, b.visible = x, y, visible
	return b
}

func (b TerminalBuffer) WithStatus(title string, running bool, hookState, errorText string) TerminalBuffer {
	b.title, b.running, b.hookState, b.errorText = title, running, hookState, errorText
	return b
}

func (b TerminalBuffer) viewport() []string {
	if len(b.styled) > 0 {
		return b.styled
	}
	return b.lines
}

func (b TerminalBuffer) VisibleLines(height int) []string {
	if height <= 0 {
		return nil
	}
	rows := b.viewport()
	start, end := b.lineWindow(height)
	out := make([]string, 0, end-start)
	if start < len(b.scrollback) {
		out = append(out, b.scrollback[start:min(end, len(b.scrollback))]...)
	}
	if end > len(b.scrollback) {
		out = append(out, rows[max(0, start-len(b.scrollback)):end-len(b.scrollback)]...)
	}
	return out
}

func (b TerminalBuffer) lineWindow(height int) (start, end int) {
	end = len(b.scrollback) + len(b.viewport()) - b.offset
	return max(0, end-height), end
}

// VisibleCursor maps the physical cursor into the projected line window.
func (b TerminalBuffer) VisibleCursor(height int) (x, y int, visible bool) {
	x, y, visible = b.Cursor()
	start, _ := b.lineWindow(height)
	y += len(b.scrollback) - start
	return x, y, visible && b.offset == 0 && y >= 0 && y < height
}

// HasContent reports whether the frame has any nonblank rows.
func (b TerminalBuffer) HasContent() bool {
	rows := b.lines
	if len(rows) == 0 {
		rows = b.styled
	}
	return slices.ContainsFunc(rows, hasTerminalText) || slices.ContainsFunc(b.scrollback, hasTerminalText)
}

func hasTerminalText(line string) bool { return strings.TrimSpace(line) != "" }

// WithScroll moves the viewport delta rows towards older output.
func (b TerminalBuffer) WithScroll(delta int) TerminalBuffer {
	b.offset += max(-b.offset, min(delta, len(b.scrollback)-b.offset))
	return b
}

func (b TerminalBuffer) JumpBottom() TerminalBuffer {
	b.offset = 0
	return b
}

// SameFrame compares daemon state independently of the viewport offset.
func (b TerminalBuffer) SameFrame(other TerminalBuffer) bool {
	return b.paneID == other.paneID && b.size == other.size &&
		b.x == other.x && b.y == other.y && b.visible == other.visible &&
		b.title == other.title && b.running == other.running &&
		b.hookState == other.hookState && b.errorText == other.errorText &&
		slices.Equal(b.lines, other.lines) && slices.Equal(b.styled, other.styled) &&
		slices.Equal(b.scrollback, other.scrollback)
}

// TerminalFrameEvent carries a frame from the host through the input pipeline.
type TerminalFrameEvent struct{ buffer TerminalBuffer }

func NewTerminalFrameEvent(buffer TerminalBuffer) TerminalFrameEvent {
	return TerminalFrameEvent{buffer: buffer}
}

func (e TerminalFrameEvent) TerminalBuffer() TerminalBuffer { return e.buffer }
func (TerminalFrameEvent) isInputEvent()                    {}

// TerminalSpawnEvent delivers the daemon launch and record creation outcome.
type TerminalSpawnEvent struct {
	ref       Ref
	errorText string
}

func NewTerminalSpawnEvent(ref Ref, errorText string) TerminalSpawnEvent {
	return TerminalSpawnEvent{ref: ref, errorText: errorText}
}

func (e TerminalSpawnEvent) Ref() Ref      { return e.ref }
func (e TerminalSpawnEvent) Error() string { return e.errorText }
func (TerminalSpawnEvent) isInputEvent()   {}

// LayoutEvent requests a paint after mounting or changing the render target.
type LayoutEvent struct{}

func (LayoutEvent) isInputEvent() {}

func (s Screen) WithTerminalBuffer(buffer TerminalBuffer) Screen {
	if prior, ok := s.TerminalBuffer(buffer.PaneID()); ok && prior.ScrollOffset() > 0 {
		growth := max(0, len(buffer.scrollback)-len(prior.scrollback))
		buffer = buffer.JumpBottom().WithScroll(prior.ScrollOffset() + growth)
	}
	return s.setTerminalBuffer(buffer)
}

func (s Screen) TerminalBuffer(paneID string) (TerminalBuffer, bool) {
	buffer, ok := s.terminals[paneID]
	return buffer, ok
}

func (s Screen) UpdateTerminalBuffer(paneID string, fn func(TerminalBuffer) TerminalBuffer) Screen {
	buffer, ok := s.TerminalBuffer(paneID)
	if !ok {
		return s
	}
	return s.setTerminalBuffer(fn(buffer))
}

func (s Screen) setTerminalBuffer(buffer TerminalBuffer) Screen {
	if buffer.PaneID() == "" {
		return s
	}
	s.terminals = maps.Clone(s.terminals)
	if s.terminals == nil {
		s.terminals = make(map[string]TerminalBuffer)
	}
	s.terminals[buffer.PaneID()] = buffer
	return s
}

// TerminalInputPane identifies the focused pane in typing or leader mode.
func (s Screen) TerminalInputPane() string {
	page := s.Top().Page()
	focus, _ := page.FocusedRegion()
	if _, ok := focus.Input(); ok {
		return ""
	}
	r, ok := page.TerminalRegion(focus)
	if !ok || r.LocalMode() == TerminalBrowseMode {
		return ""
	}
	return r.PaneID()
}

// TerminalRegion resolves a region displaying a pane directly or through its
// sibling's selection. The same derived responder drives input and projection.
func (p Page) TerminalRegion(r Region) (Region, bool) {
	paneID := r.PaneID()
	switch {
	case r.Follows() != "" && r.FollowMode() != FollowDebounced && !r.IsCollectionFollower():
		record, ok := p.FollowedRecord(r)
		if !ok {
			return Region{}, false
		}
		view := r.ViewKey()
		if view == "" {
			view = record.DefaultRoute().View
		}
		if view == "screen" {
			paneID = record.Ref().ID
		}
	case r.Kind() == RegionTerminal || r.ViewKey() == "screen":
		if record, ok := r.Selected(); ok {
			paneID = record.Ref().ID
		}
	}

	if paneID == "" {
		return Region{}, false
	}
	r.paneID = paneID
	r.kind = RegionTerminal
	return r, true
}

// terminalLocalMode respects a stored mode only for the same pane it was set on.
func (r Region) terminalLocalMode() string {
	if r.terminalPane == r.PaneID() && r.terminalMode != "" {
		return r.terminalMode
	}
	if r.mode != "" {
		return r.mode
	}
	return TerminalBrowseMode
}

// ExclusiveKeys restricts key dispatch to applicable captures and this region.
func (r Region) ExclusiveKeys() bool {
	return r.kind == RegionTerminal && (r.LocalMode() == TerminalInputMode || r.LocalMode() == TerminalLeaderMode)
}

// PassThroughKeys forwards unmatched input to the PTY during live typing.
func (r Region) PassThroughKeys() bool {
	return r.kind == RegionTerminal && r.LocalMode() == TerminalInputMode
}

func (r Region) terminalModeCapability(name, hint, mode string) Capability {
	return Capability{
		Name: name, Hint: hint, Owner: r.Ref(),
		Apply: func(rs RunState, _ Args) RunState {
			s := rs.Screen().UpdateRegion(r.ID(), func(current Region) Region {
				current.terminalPane, current.terminalMode = r.PaneID(), mode
				return current
			})
			if mode == TerminalInputMode {
				s = s.UpdateTerminalBuffer(r.PaneID(), TerminalBuffer.JumpBottom)
			}
			return rs.WithScreen(s.WithChord(s.Chord().Clear()))
		},
	}
}

func (r Region) terminalScroll(rs RunState, args Args) RunState {
	return rs.WithScreen(rs.Screen().UpdateTerminalBuffer(r.PaneID(), func(buffer TerminalBuffer) TerminalBuffer {
		if args.Bool("bottom", false) {
			return buffer.JumpBottom()
		}
		return buffer.WithScroll(args.Int("lines", 0))
	}))
}

func (r Region) terminalSend(rs RunState, args Args) RunState {
	key := KeyEvent{Key: args.String("key", ""), Text: args.String("text", "")}
	return rs.WithEffect(Effect{Kind: "pty.send", PaneID: r.PaneID(), Key: key})
}

func (r Region) terminalCapabilities() []Capability {
	return []Capability{
		r.terminalModeCapability("terminal.enterInput", "type", TerminalInputMode),
		r.terminalModeCapability("terminal.exitInput", "browse", TerminalBrowseMode),
		r.terminalModeCapability("terminal.leader", "leader", TerminalLeaderMode),
		{Name: "terminal.scroll", Hint: "scroll history", Owner: r.Ref(), Apply: r.terminalScroll},
		{Name: "terminal.send", Hint: "send key", Owner: r.Ref(), Apply: r.terminalSend},
	}
}
