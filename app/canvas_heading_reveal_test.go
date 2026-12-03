package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/ui"
)

// A heading jump keeps ui.scrolloff rows above the heading; scrolloff 0 puts
// it flush with the top edge.
func TestCanvasHeadingJumpKeepsScrolloff(t *testing.T) {
	offsetAfterJump := func(scrollOff int) int {
		a, d := demo(t)
		pane, _ := a.SelectedPane()
		a.cfg.userSettings[SetScrollOff] = scrollOff
		a.reloadSettings()
		var sb strings.Builder
		sb.WriteString("# Overview\n\n")
		for i := 0; i < 40; i++ {
			sb.WriteString("Filler line.\n\n")
		}
		sb.WriteString("\n## Architecture\n\n")
		for i := 0; i < 60; i++ {
			sb.WriteString("Filler line.\n\n")
		}
		res, err := a.Router.CreatePage(User, mcpui.CreatePageArgs{Pane: pane.ID, Slug: "reveal-doc", Title: "Reveal",
			Root: ui.ViewNode{Kind: ui.KindMarkdown, Props: map[string]any{"markdown": sb.String()}}})
		if err != nil {
			t.Fatal(err)
		}
		a.Shell.State = a.jumpToPage(a.State(), res.ID)
		d.Keys("enter")
		d.Frame()
		d.Keys("}")
		return a.pageScrollOffset(res.ID)
	}
	flush, margin := offsetAfterJump(0), offsetAfterJump(5)
	if flush == 0 || margin != flush-5 {
		t.Fatalf("offset scrolloff 5 = %d, scrolloff 0 = %d, want 5 fewer", margin, flush)
	}
}
