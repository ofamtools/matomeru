package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The palette verbs run the same PaneTools as the CLI and MCP: deprecate is
// immediate, rotate writes the handoff in the background and then starts the
// successor.
func TestPaletteDeprecatesAndRotatesAPane(t *testing.T) {
	f := setupCaptureFixture(t)
	tools := f.app.paneLifecycleTools()
	tools.Handoffs.Dir = t.TempDir()
	tools.Handoffs.Runner = nil
	send := func(id string) {
		f.driver.Send(core.CommandEvent{Command: core.Command{ID: id, Args: map[string]any{"pane": f.paneA.ID}, Actor: User}})
	}
	paneA := func() data.Record {
		rec, err := f.app.Store.Get(f.paneA.Ref())
		if err != nil {
			t.Fatal(err)
		}
		return *rec
	}

	send(CmdPaneDeprecate)
	if !data.IsPaneDeprecated(paneA()) {
		t.Fatal("pane.deprecate did not mark the pane deprecated")
	}
	send(CmdPaneUndeprecate)
	if data.IsPaneDeprecated(paneA()) {
		t.Fatal("pane.undeprecate left the pane deprecated")
	}

	send(CmdPaneRotate)
	f.app.WaitBackground()
	f.app.Shell.Update(wakeMsg())
	if !data.IsPaneDeprecated(paneA()) {
		t.Fatal("pane.rotate did not deprecate the old pane")
	}
	successors, err := f.app.Store.Related(f.paneA.Ref(), data.RelContinues, data.Incoming)
	if err != nil || len(successors) != 1 {
		t.Fatalf("panes continuing the rotated pane = %v, %v", successors, err)
	}
	doc, ok := f.app.Store.PaneHandoffDocument(successors[0].From)
	if !ok || !strings.HasPrefix(doc.Text("filePath"), tools.Handoffs.Dir) {
		t.Fatalf("successor handoff document = %v (ok=%v)", doc, ok)
	}
}
