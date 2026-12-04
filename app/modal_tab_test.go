package app

import (
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
)

// modal.tab (") moves the open modal into a page tab: the overlay is gone,
// the same picker object is the page, listed in the tab strip, and it keeps
// working there (j moves its cursor, / filters it); [ and ] leave it and
// come back; view.tab.close closes it.
func TestModalTabPromotesThePicker(t *testing.T) {
	a, d := demoLegacy(t)
	d.Keys("g", "n")
	pm := a.activePicker("nouns").Model()
	d.Keys("\"")
	if a.Modal() != "" {
		t.Fatalf("after \": modal %q still open", a.Modal())
	}
	tab := a.State().ActivePage
	vt := a.viewTabByID(tab)
	if vt == nil || vt.body == nil || vt.body.ID() != "nouns" {
		t.Fatalf("after \": active page %q is not the promoted nouns picker", tab)
	}
	listed := false
	for _, def := range a.buildDynamicViewTabs() {
		listed = listed || def.id == tab
	}
	if !listed {
		t.Fatalf("promoted tab %q missing from the tab strip", tab)
	}
	if a.Mode() != ModePicker {
		t.Fatalf("promoted page mode = %q, want %q", a.Mode(), ModePicker)
	}
	d.Keys("j", "j")
	if pm.SelectedIdx != 2 {
		t.Fatalf("j j on the promoted page: row %d, want 2", pm.SelectedIdx)
	}
	d.Keys("/")
	d.Type("task")
	if pm.Query != "task" || a.Mode() != ModePickerFilter {
		t.Fatalf("filter on the promoted page: query %q mode %q", pm.Query, a.Mode())
	}
	if frame := d.Frame(); !strings.Contains(frame, "task") {
		t.Fatalf("promoted page frame does not show the picker:\n%s", frame)
	}
	d.Keys("esc", "[")
	if a.State().ActivePage == tab {
		t.Fatalf("[ did not leave the promoted tab")
	}
	if a.viewTabByID(tab) == nil {
		t.Fatalf("leaving the tab closed it")
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdViewTabClose, Args: map[string]any{"id": tab}, Actor: User}})
	if a.viewTabByID(tab) != nil {
		t.Fatalf("view.tab.close left the promoted tab open")
	}
}
