package values

import (
	"slices"
	"testing"
)

func TestTerminalBufferViewport(t *testing.T) {
	plain := []string{"screen 1", "screen 2"}
	styled := []string{"styled 1", "styled 2"}
	history := []string{"old 1", "old 2"}
	size := Size{Width: 20, Height: 2}
	buffer := NewTerminalBuffer("p1", plain, styled, history, size).WithCursor(3, 1, true)
	plain[0], styled[0], history[0] = "", "", ""
	buffer.Styled()[1] = ""
	buffer.Lines()[1] = ""
	buffer.Scrollback()[1] = ""
	if !slices.Equal(buffer.Lines(), []string{"screen 1", "screen 2"}) {
		t.Fatalf("plain rows aliased: %q", buffer.Lines())
	}
	if got := buffer.VisibleLines(3); !slices.Equal(got, []string{"old 2", "styled 1", "styled 2"}) {
		t.Fatalf("bottom viewport = %q", got)
	}
	if x, y, visible := buffer.VisibleCursor(1); x != 3 || y != 0 || !visible {
		t.Fatalf("clipped cursor = %d, %d, %v", x, y, visible)
	}
	if x, y, visible := buffer.VisibleCursor(3); x != 3 || y != 2 || !visible {
		t.Fatalf("cursor below history prefix = %d, %d, %v", x, y, visible)
	}
	scrolled := buffer.WithScroll(9)
	if got := scrolled.VisibleLines(2); !slices.Equal(got, []string{"old 1", "old 2"}) {
		t.Fatalf("scrolled viewport = %q", got)
	}
	if _, _, visible := scrolled.VisibleCursor(2); visible {
		t.Fatal("cursor visible in history")
	}
	if !buffer.SameFrame(scrolled) || scrolled.JumpBottom().ScrollOffset() != 0 || buffer.ScrollOffset() != 0 {
		t.Fatal("local scrolling changed the daemon frame")
	}

	before := Screen{}.WithTerminalBuffer(buffer).UpdateTerminalBuffer("p1", func(b TerminalBuffer) TerminalBuffer {
		return b.WithScroll(1)
	})
	updated := NewTerminalBuffer("p1", []string{"screen 2", "screen 3"}, nil, []string{"old 1", "old 2", "styled 1"}, size)
	after, _ := before.WithTerminalBuffer(updated).TerminalBuffer("p1")
	prior, _ := before.TerminalBuffer("p1")
	if got := after.VisibleLines(2); !slices.Equal(got, prior.VisibleLines(2)) {
		t.Fatalf("incoming output moved the history viewport: after=%q before=%q", got, prior.VisibleLines(2))
	}
	if prior.ScrollOffset() != 1 || after.ScrollOffset() != 2 || after.SameFrame(prior) {
		t.Fatalf("scroll positions prior=%d after=%d", prior.ScrollOffset(), after.ScrollOffset())
	}
}
