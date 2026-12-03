package app

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/widgets/table"
)

func contextRecordOccurrences(t *testing.T, a *App, paneID, value string) (int, bool) {
	t.Helper()
	res, err := a.Store.Query(data.Query{Kind: data.KindContext})
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range res.Items {
		if p, _ := rec.RefField("pane"); p.ID == paneID && rec.Text("value") == value {
			return recordIntField(rec, data.ContextOccurrencesField), true
		}
	}
	return 0, false
}

func collectedByValue(items []CollectedContextItem, value string) (CollectedContextItem, bool) {
	for _, it := range items {
		if it.Value == value {
			return it, true
		}
	}
	return CollectedContextItem{}, false
}

// A capture counts a sighting: a prompt each time, a screen only when the
// item reappears, a new pane as its own record; the total spans panes.
func TestContextCaptureCountsOccurrences(t *testing.T) {
	a, _ := demo(t)
	const url = "https://occ.example.com/page"
	shell := mkRec(t, a, data.KindPane, map[string]any{"title": "shell-occ", "harness": ""})
	other := mkRec(t, a, data.KindPane, map[string]any{"title": "shell-occ-2", "harness": ""})

	a.harvestScreenLines(shell, []string{"see " + url}, 80, 1)
	if n, ok := contextRecordOccurrences(t, a, shell.ID, url); !ok || n != 1 {
		t.Fatalf("first sighting: occurrences = %d (record %v), want 1", n, ok)
	}
	a.harvestScreenLines(shell, []string{"see " + url, "more output"}, 80, 2)
	if n, _ := contextRecordOccurrences(t, a, shell.ID, url); n != 1 {
		t.Fatalf("still on screen: occurrences = %d, want 1", n)
	}
	a.harvestScreenLines(shell, []string{"scrolled away"}, 80, 3)
	a.harvestScreenLines(shell, []string{"again " + url}, 80, 4)
	if n, _ := contextRecordOccurrences(t, a, shell.ID, url); n != 2 {
		t.Fatalf("reappeared: occurrences = %d, want 2", n)
	}
	a.harvestPrompt(shell, "open "+url+" please")
	if n, _ := contextRecordOccurrences(t, a, shell.ID, url); n != 3 {
		t.Fatalf("named in a prompt: occurrences = %d, want 3", n)
	}

	a.harvestScreenLines(other, []string{url}, 80, 1)
	if n, ok := contextRecordOccurrences(t, a, other.ID, url); !ok || n != 1 {
		t.Fatalf("new pane: occurrences = %d (record %v), want its own record at 1", n, ok)
	}
	it, ok := collectedByValue(a.allContextItems(), url)
	if !ok || it.Total != 4 {
		t.Fatalf("total across panes = %d (found %v), want 4", it.Total, ok)
	}
}

// context.sort orders the collected lists: occurrence (default) puts the
// most-seen unmarked item first, recent the last-seen one.
func TestContextSortSettingOrdersCollectedItems(t *testing.T) {
	a, _ := demo(t)
	const busy, fresh = "https://busy.example.com", "https://fresh.example.com"
	shell := mkRec(t, a, data.KindPane, map[string]any{"title": "shell-sort", "harness": ""})
	for i := range 3 {
		a.harvestPrompt(shell, "check "+busy+" ("+string(rune('a'+i))+")")
	}
	a.harvestPrompt(shell, "now "+fresh)

	first := func() string {
		var vals, rows []string
		for _, it := range a.paneContextItems(shell.ID) {
			if it.Value == busy || it.Value == fresh {
				vals = append(vals, it.Value)
			}
		}
		// The Context index lists its records in the same order.
		for _, row := range a.records("context.order.test", data.KindContext).Rows {
			if v := row.Cells["value"]; v == busy || v == fresh {
				rows = append(rows, v.(string))
			}
		}
		if len(vals) != 2 || !slices.Equal(vals, rows) {
			t.Fatalf("picker items %v, index rows %v: want both, in one order", vals, rows)
		}
		return vals[0]
	}
	if got := first(); got != busy {
		t.Errorf("occurrence order starts with %s, want %s", got, busy)
	}
	a.cfg.userSettings[data.OrderingSettingKey(data.KindContext)] = "recent"
	a.reloadSettings()
	if got := first(); got != fresh {
		t.Errorf("recent order starts with %s, want %s", got, fresh)
	}
}

// context.showOccurrences on (default) adds the Seen column and picker
// badge; off leaves both out.
func TestContextShowOccurrencesSetting(t *testing.T) {
	a, _ := demo(t)
	it := CollectedContextItem{Occurrences: 2, Total: 12}
	hasSeen := func() bool {
		return slices.ContainsFunc(a.projectContextColumns(), func(c table.Column) bool { return c.Key == "occurrences" })
	}
	if !hasSeen() || len(a.occurrenceBadges(it)) != 1 || a.occurrenceBadges(it)[0].Text != "×12" {
		t.Fatalf("on: Seen column %v, badges %v", hasSeen(), a.occurrenceBadges(it))
	}
	a.cfg.userSettings[SetContextShowOccurrences] = false
	a.reloadSettings()
	if hasSeen() || len(a.occurrenceBadges(it)) != 0 {
		t.Fatalf("off: Seen column %v, badges %v", hasSeen(), a.occurrenceBadges(it))
	}
}

// In the live app sightings wait in memory for the flush window and go to
// the store as one change set, keeping the highest count; a window of 0
// writes each capture at once.
func TestContextSightingsFlushAsOneChangeSet(t *testing.T) {
	a, _ := demo(t)
	a.opts.Live = true
	idx := a.ensureContextIndex()
	rec := mkRec(t, a, data.KindContext, map[string]any{"title": "u", "value": "https://flush.example.com", data.ContextOccurrencesField: 1})
	patch := func(n int) []data.PatchInput {
		return []data.PatchInput{{Ref: rec.Ref(), Fields: map[string]any{data.ContextOccurrencesField: n}}}
	}
	stored := func() int {
		got, err := a.Store.Get(rec.Ref())
		if err != nil {
			t.Fatal(err)
		}
		return recordIntField(*got, data.ContextOccurrencesField)
	}
	before, _ := a.Store.LatestChangeSetNumber()
	a.writeSightings(idx, patch(3))
	a.writeSightings(idx, patch(2)) // a reload started from the stored count
	if n, _ := a.Store.LatestChangeSetNumber(); n != before || stored() != 1 {
		t.Fatalf("within the window: change sets %d -> %d, stored %d; want nothing written", before, n, stored())
	}
	a.flushSightings(idx)
	if n, _ := a.Store.LatestChangeSetNumber(); n != before+1 || stored() != 3 {
		t.Fatalf("flush: change sets %d -> %d, stored %d; want one change set holding 3", before, n, stored())
	}

	a.cfg.userSettings[SetContextSightingFlushSeconds] = 0
	a.reloadSettings()
	a.writeSightings(idx, patch(4))
	if n, _ := a.Store.LatestChangeSetNumber(); n != before+2 || stored() != 4 {
		t.Fatalf("window 0: change sets %d -> %d, stored %d; want written at once", before, n, stored())
	}
}

// A scope's first capture in a session (a page or document read again at
// start) is the baseline: items already recorded are not counted again.
func TestContextFirstCaptureOfSessionIsBaseline(t *testing.T) {
	a, _ := demo(t)
	const url = "https://baseline.example.com/page"
	shell := mkRec(t, a, data.KindPane, map[string]any{"title": "shell-base", "harness": ""})
	a.harvestScreenLines(shell, []string{"see " + url}, 80, 1)
	idx := a.ensureContextIndex()
	idx.mu.Lock()
	idx.sightings = nil // a new session: no scope captured yet
	idx.mu.Unlock()
	a.harvestScreenLines(shell, []string{"see " + url}, 80, 2)
	if n, _ := contextRecordOccurrences(t, a, shell.ID, url); n != 1 {
		t.Fatalf("restart re-read: occurrences = %d, want 1", n)
	}
}
