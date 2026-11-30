package views

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
)

func TestNeedsMeStrip(t *testing.T) {
	entries := []data.NeedsMeEntry{{Reason: "open question"}, {Reason: "review ready"}, {Reason: "waiting for input"}, {Reason: "fourth omitted"}}
	node := NeedsMeStripView(entries, 1)
	text := node.Props["text"].(string)
	if !strings.Contains(text, "What needs me · 4") || !strings.Contains(text, "review ready") || strings.Contains(text, "fourth omitted") {
		t.Fatalf("strip = %q", text)
	}
	frame, _ := ui.Render(node, ui.DefaultDarkTheme(), "", 100, 1)
	if !strings.Contains(frame.ANSI, "What needs me") {
		t.Fatalf("strip failed render: %q", frame.ANSI)
	}
	if empty := NeedsMeStripView(nil, -1); empty.Facts["empty"] != true || empty.Facts["count"] != 0 {
		t.Fatalf("empty strip = %+v", empty)
	}
}
