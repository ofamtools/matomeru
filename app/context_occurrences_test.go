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
		if rec.Text("value") == value { // one record per value, wherever it was seen
			_ = paneID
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
	if n, ok := contextRecordOccurrences(t, a, other.ID, url); !ok || n != 4 {
		t.Fatalf("new pane: occurrences = %d (record %v), want the value's one record at 4", n, ok)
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

// A sighting is an occurrence record of the value's one context record:
// the record's cached tally grows, the row names the pane, and the store
// revision does not move.
func TestContextSightingIsAnOccurrence(t *testing.T) {
	a, _ := demo(t)
	const url = "https://occ-row.example.com/page"
	shell := mkRec(t, a, data.KindPane, map[string]any{"title": "shell-row", "harness": ""})
	other := mkRec(t, a, data.KindPane, map[string]any{"title": "shell-row-2", "harness": ""})
	a.harvestScreenLines(shell, []string{"see " + url}, 80, 1)
	rev, _ := a.Store.LatestChangeSetNumber()
	a.harvestScreenLines(other, []string{url}, 80, 1)
	if n, _ := a.Store.LatestChangeSetNumber(); n != rev {
		t.Fatalf("a sighting moved the revision %d -> %d", rev, n)
	}
	recs, err := a.Store.FindContextByCanonKey(a.contextCanonKey("url", url))
	if err != nil || len(recs) != 1 {
		t.Fatalf("records of the value = %d (%v), want 1", len(recs), err)
	}
	if n := recordIntField(recs[0], data.ContextOccurrencesField); n != 2 {
		t.Fatalf("cached tally = %d, want 2", n)
	}
	rows, _ := a.Store.Query(data.Query{Kind: data.KindContextOccurrence})
	panes := map[string]bool{}
	for _, row := range rows.Items {
		if c, _ := row.RefField("context"); c.ID == recs[0].ID {
			p, _ := row.RefField("pane")
			panes[p.ID] = true
		}
	}
	if !panes[shell.ID] || !panes[other.ID] {
		t.Fatalf("occurrence panes = %v, want both panes", panes)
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

// context.ignoreValues leaves matching values (exact or glob) out of a
// capture: no record, no occurrence.
func TestContextIgnoreValues(t *testing.T) {
	a, _ := demo(t)
	a.cfg.userSettings[SetContextIgnoreValues] = []any{"~/hub-ignored", "https://ignored.example.com/*"}
	a.reloadSettings()
	shell := mkRec(t, a, data.KindPane, map[string]any{"title": "shell-ignore", "harness": ""})
	a.harvestPrompt(shell, "see ~/hub-ignored and https://ignored.example.com/a and https://kept.example.com/b")
	if _, ok := contextRecordOccurrences(t, a, shell.ID, "https://kept.example.com/b"); !ok {
		t.Fatal("a value no entry matches was not recorded")
	}
	for _, v := range []string{"~/hub-ignored", "https://ignored.example.com/a"} {
		if _, ok := contextRecordOccurrences(t, a, shell.ID, v); ok {
			t.Errorf("ignored value %q was recorded", v)
		}
	}
}
