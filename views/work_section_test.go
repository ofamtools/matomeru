package views

import (
	"strings"
	"testing"

	"ofam.dev/ochazuke/ui"
)

func TestWorkSectionViewTabsAndFacts(t *testing.T) {
	tabs := []WorkViewTab{{ID: "outline", Label: "Outline"}, {ID: "queue", Label: "Queue"}, {ID: "lanes", Label: "Lanes", Extra: true}}
	body := ui.ViewNode{ID: "body", Kind: ui.KindPanel, Facts: map[string]any{"isTree": true}}

	node := WorkSectionView(WorkSectionSpec{Tabs: tabs, ActiveView: "outline", Grouping: "queue", GroupingLabel: "Queue", Grouped: true, Hint: "v view", Body: body})
	strip, _ := node.Find(WorkSectionTabsID).Props["text"].(string)
	if !strings.Contains(strip, "[Outline]") || !strings.Contains(strip, " Queue ") || strings.Contains(strip, "Lanes") || !strings.Contains(strip, "group: Queue") {
		t.Errorf("tab strip = %q, want the active tab bracketed, the extra tab hidden and the grouping shown", strip)
	}
	if node.Scope != ScopeProjectContent || node.Find("body") == nil {
		t.Errorf("work section scope %q or body missing", node.Scope)
	}
	for k, want := range map[string]any{"workSection": true, "workView": "outline", "workGrouping": "queue", "workGrouped": true, "workGroupable": true, "isTree": true} {
		if node.Facts[k] != want {
			t.Errorf("fact %s = %v, want %v", k, node.Facts[k], want)
		}
	}

	extra := WorkSectionView(WorkSectionSpec{Tabs: tabs, ActiveView: "lanes", Body: body})
	strip, _ = extra.Find(WorkSectionTabsID).Props["text"].(string)
	if !strings.Contains(strip, "[Lanes]") || strings.Contains(strip, "group:") || extra.Facts["workGroupable"] != false {
		t.Errorf("extra view strip = %q facts = %v, want the extra tab shown while active and no grouping", strip, extra.Facts)
	}
}
