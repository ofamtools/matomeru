package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
)

func TestWorkLegendCatalogInFeaturesIndicators(t *testing.T) {
	a, _ := newFeaturesTestApp(t, Options{FS: smokeFS()})
	snap := a.collectFeaturesSnapshot()
	detail := a.buildFeaturesDetail(snap, "domain:indicators")
	if len(detail.DomainGroups) != 1 {
		t.Fatalf("Indicators groups = %d, want one", len(detail.DomainGroups))
	}
	marks := data.WorkMarkCatalog()
	rows := workLegendIndicators()
	if len(rows) != len(marks) {
		t.Fatalf("legend rows = %d, catalog entries = %d", len(rows), len(marks))
	}
	listed := map[string]views.DomainOccurrence{}
	for _, row := range detail.DomainGroups[0].Items {
		if strings.HasPrefix(row.ID, "ind.work.mark.") {
			if _, exists := listed[row.ID]; exists {
				t.Fatalf("duplicate legend row %q", row.ID)
			}
			listed[row.ID] = row
		}
	}
	if len(listed) != len(marks) {
		t.Fatalf("Indicators has %d work marks, want %d", len(listed), len(marks))
	}
	b := &featuresOutlineBuilder{a: a, fo: &featuresOutlineState{meta: map[string]featuresOutlineNodeMeta{}}}
	for i, mark := range marks {
		row := listed[rows[i].ID]
		if row.Name != mark.Label || row.Glyph != mark.Glyph || row.Tone != mark.Tone || row.Summary != mark.Meaning || row.Summary == "" {
			t.Fatalf("legend for %s = %+v, catalog = %+v", mark.Key, row, mark)
		}
		node := b.domainOccurrenceTreeNode(DomainIndicatorsKey, i, row)
		if node.Icon != mark.Glyph || node.IconTone != mark.Tone || !strings.Contains(node.Label, mark.Label) || !strings.Contains(node.Label, mark.Meaning) {
			t.Fatalf("rendered legend row for %s = %+v", mark.Key, node)
		}
	}
}

func TestWorkLegendModalForExternalUser(t *testing.T) {
	a, d := newFeaturesTestApp(t, Options{FS: smokeFS()})
	available := false
	for _, entry := range a.paletteEntries() {
		available = available || entry.Spec.ID == CmdWorkLegend
	}
	if !available {
		t.Fatal("work.legend is not available in the external user's palette")
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdWorkLegend, Actor: User}})
	pm := a.activePicker(CmdWorkLegend)
	if pm == nil {
		t.Fatal("work.legend did not open the legend modal")
	}
	marks := data.WorkMarkCatalog()
	items := pm.Model().Items
	if len(items) != len(marks) {
		t.Fatalf("legend rows = %d, catalog entries = %d", len(items), len(marks))
	}
	frame := d.Frame()
	for i, mark := range marks {
		if items[i].ID != mark.Key || items[i].Title != mark.Label+" — "+mark.Meaning || len(items[i].Badges) != 1 || items[i].Badges[0].Text != mark.Glyph || items[i].Badges[0].Tone != mark.Tone {
			t.Errorf("legend row %d = %+v, catalog = %+v", i, items[i], mark)
		}
		if !strings.Contains(frame, mark.Glyph) || !strings.Contains(frame, mark.Meaning) {
			t.Errorf("rendered legend is missing %s: %s", mark.Key, frame)
		}
	}
	d.Keys("q")
	if a.activePicker(CmdWorkLegend) != nil {
		t.Fatal("q did not dismiss the legend")
	}
}
