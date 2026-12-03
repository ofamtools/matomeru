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
	entries := a.workLegendEntries()
	items := pm.Model().Items
	if len(items) != len(entries) {
		t.Fatalf("legend rows = %d, entries = %d", len(items), len(entries))
	}
	for i, e := range entries {
		if items[i].ID != e.ID || items[i].Title != e.title() || len(items[i].Badges) != 1 || items[i].Badges[0].Text != e.Glyph || items[i].Badges[0].Tone != e.Tone {
			t.Errorf("legend row %d = %+v, entry = %+v", i, items[i], e)
		}
	}
	// Every gutter column is listed left to right with each of its glyphs,
	// then the status icons and the row badges.
	var order []string
	for _, e := range entries {
		if len(order) == 0 || order[len(order)-1] != e.Where {
			order = append(order, e.Where)
		}
	}
	if got, want := strings.Join(order, "|"), "Gutter 1 attention|Gutter 2 refinement|Gutter 3 pipeline|Gutter 4 starred|Gutter 5 pinned|Gutter 6 archived|Gutter 7 subtasks|Status icon|Badge"; got != want {
		t.Fatalf("legend order = %q, want %q", got, want)
	}
	glyphs := map[string]string{}
	for _, e := range entries {
		glyphs[e.ID] = e.Glyph
	}
	for id, glyph := range map[string]string{
		"gutter.attention.needs-you": "!", "gutter.attention.unread": "•",
		"gutter.refinement.idea": "◇", "gutter.refinement.raw": "≈", "gutter.refinement.proposal": "✦", "gutter.refinement.ready": "◆",
		"gutter.pipeline.running": "●", "gutter.pipeline.sent": "◐", "gutter.pipeline.queued": "◎", "gutter.pipeline.done": "✓",
		"gutter.starred.starred": "★", "gutter.pinned.pinned": "⌖", "gutter.archived.archived": "▣",
		"gutter.subtasks.subtasks": "+",
		"status.todo":              "○", "status.active": "▶", "status.blocked": "!", "status.done": "✓",
		"badge.unreviewed": data.WorkUnreviewedGlyph,
	} {
		if glyphs[id] != glyph {
			t.Errorf("legend %s = %q, want %q", id, glyphs[id], glyph)
		}
	}
	if frame := d.Frame(); !strings.Contains(frame, "Gutter 1 attention") || !strings.Contains(frame, "Needs you") {
		t.Errorf("rendered legend is missing the first gutter column: %s", frame)
	}
	d.Keys("q")
	if a.activePicker(CmdWorkLegend) != nil {
		t.Fatal("q did not dismiss the legend")
	}
}
