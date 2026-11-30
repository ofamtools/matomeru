package views

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
)

const NeedsMeStripID = "work.needs-me.strip"

// NeedsMeStripView is a mountable one-line summary. All styling uses the
// existing theme vocabulary; reasons and ordering come from its pure input.
func NeedsMeStripView(entries []data.NeedsMeEntry, focusedIdx int) ui.ViewNode {
	var line spanLine
	line.write(fmt.Sprintf(" What needs me · %d", len(entries)), "muted")
	for i, entry := range entries[:min(3, len(entries))] {
		tone := "muted"
		if i == focusedIdx {
			tone = "accent"
		}
		line.write("  ·  "+strings.Join(strings.Fields(entry.Reason), " "), tone)
	}
	return fixed(ui.ViewNode{ID: NeedsMeStripID, Kind: ui.KindText,
		Facts: map[string]any{"count": len(entries), "empty": len(entries) == 0},
		Props: map[string]any{"text": line.String(), "spans": line.spans},
	}, 1)
}
