package app

import (
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
)

func TestProjectWorkNeedsMeStripPlacementAndOptOut(t *testing.T) {
	a, _, store := newIdeasApp(t)
	project := makeNeedsMeRecord(t, store, data.KindTask, map[string]any{"title": "Project"})
	other := makeNeedsMeRecord(t, store, data.KindTask, map[string]any{"title": "Other project"})
	makeNeedsMeRecord(t, store, data.KindQuestion, map[string]any{"prompt": "Here", "task": project.Ref()})
	makeNeedsMeRecord(t, store, data.KindQuestion, map[string]any{"prompt": "Elsewhere", "task": other.Ref()})
	ref := project.Ref()
	ws := a.collectProjectWorkspaceData("Project", &ref)
	for _, enabled := range []bool{true, false} {
		a.cfg.userSettings[SetWorkNeedsMeStrip] = enabled
		a.reloadSettings()
		for _, view := range workViewSpecs {
			a.setWorkView(ws.projectKey, view.ID)
			body := a.projectSectionWork(a.State(), ws)
			strip := body.Find(views.NeedsMeStripID)
			if !enabled {
				if strip != nil || body.Children[0].ID != views.WorkSectionTabsID {
					t.Fatalf("%s: disabled strip remains in Work", view.ID)
				}
				continue
			}
			if strip == nil || body.Children[0].ID != views.NeedsMeStripID || body.Children[1].ID != views.WorkSectionTabsID {
				t.Fatalf("%s: strip must precede the tabs and active body", view.ID)
			}
			if strip.Facts["count"] != 1 || strip.Focusable || strip.Box.FixedH != 1 {
				t.Fatalf("%s: want one project entry in a display-only line, got %+v", view.ID, strip)
			}
		}
	}
}
