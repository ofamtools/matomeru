package app

import (
	"testing"

	"ofam.dev/matomeru/data"
)

func occurrenceRows(t *testing.T, a *App) int {
	t.Helper()
	res, err := a.Store.Query(data.Query{Kind: data.KindContextOccurrence, IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	return len(res.Items)
}

// restartContextIndex gives the app the empty context index of a new
// process over the same store.
func restartContextIndex(a *App) { a.ctx = newContextController() }

// context.dedupeBaselineOccurrences on (default): a document read again
// after a start writes no occurrence for a value already counted from it;
// off: every start counts it once more.
func TestContextBaselineOccurrencesSetting(t *testing.T) {
	a, _ := demo(t)
	const file = "/tmp/baseline-dedupe.md"
	// The value's one record is first seen in a pane, so the document's
	// item (no pane) is new to the index of every new process.
	shell := mkRec(t, a, data.KindPane, map[string]any{"title": "shell-baseline", "harness": ""})
	a.harvestPrompt(shell, "open "+file)
	mkRec(t, a, data.KindDocument, map[string]any{"title": "baseline doc", "filePath": file})
	a.allContextItems()
	first := occurrenceRows(t, a)
	if first < 2 {
		t.Fatalf("%d occurrence rows after the prompt and the document, want both sightings", first)
	}

	restartContextIndex(a)
	a.allContextItems()
	if got := occurrenceRows(t, a); got != first {
		t.Fatalf("a restart wrote %d occurrence rows for an unchanged document, want 0", got-first)
	}
	if _, ok := collectedByValue(a.allContextItems(), file); !ok {
		t.Fatal("the document's item is missing from the index after the restart")
	}

	setAppSetting(a, SetContextDedupeBaseline, false)
	restartContextIndex(a)
	a.allContextItems()
	if got := occurrenceRows(t, a); got != first+1 {
		t.Fatalf("dedupe off: a restart wrote %d occurrence rows, want 1", got-first)
	}
}

func postedCount(a *App) int {
	a.rt.live.inboxMu.Lock()
	defer a.rt.live.inboxMu.Unlock()
	return len(a.rt.live.inbox)
}

// context.syncInBackground on (default): a live TUI harvests stored pages
// and documents off the UI goroutine and wakes the app when the index
// moved; off: the harvest runs inside the call that asks for context.
func TestContextSyncInBackgroundSetting(t *testing.T) {
	a, _ := demo(t)
	a.allContextItems() // the demo's own pages and documents
	a.opts.Live = true

	const inline = "/tmp/sync-inline.md"
	setAppSetting(a, SetContextSyncInBackground, false)
	mkRec(t, a, data.KindDocument, map[string]any{"title": "inline doc", "filePath": inline})
	posted := postedCount(a)
	if _, ok := collectedByValue(a.allContextItems(), inline); !ok {
		t.Fatal("background sync off: the document is not harvested inside the call")
	}
	if got := postedCount(a); got != posted {
		t.Fatalf("background sync off posted %d results", got-posted)
	}

	const later = "/tmp/sync-background.md"
	setAppSetting(a, SetContextSyncInBackground, true)
	mkRec(t, a, data.KindDocument, map[string]any{"title": "background doc", "filePath": later})
	posted = postedCount(a)
	a.allContextItems()
	a.WaitBackground()
	if got := postedCount(a); got != posted+1 {
		t.Fatalf("background sync posted %d wake-ups, want 1", got-posted)
	}
	if _, ok := collectedByValue(a.allContextItems(), later); !ok {
		t.Fatal("background sync on: the document is missing after the harvest landed")
	}
	a.WaitBackground()
}

// database.optimizeOnStart off (default): a live start leaves the planner
// statistics alone; on: it refreshes them in the background.
func TestDatabaseOptimizeOnStartSetting(t *testing.T) {
	a, _ := demo(t)
	a.opts.Live = true
	if a.optimizeStoreAsync() {
		t.Fatal("database.optimizeOnStart off (default) still optimizes")
	}
	setAppSetting(a, SetDatabaseOptimizeOnStart, true)
	if !a.optimizeStoreAsync() {
		t.Fatal("database.optimizeOnStart on does not optimize")
	}
	a.WaitBackground()
}
