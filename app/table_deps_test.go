package app

import (
	"testing"
	"time"

	"ofam.dev/matomeru/data"
)

// A record table built at one revision stays as it is while later change
// sets touch only other nouns, and is rebuilt when one touches its own.
func TestTableKeptWhileOtherNounsChange(t *testing.T) {
	a, _ := demo(t)
	const id = "tasks-under-test"
	first := a.records(id, data.KindTask)
	fast := a.nav.tableDeps[id]
	fast.cost = 0 // a fast table: no refresh gap (TestSlowTableRefreshGap)
	a.nav.tableDeps[id] = fast
	mkRec(t, a, data.KindContext, map[string]any{"title": "elsewhere", "value": "https://deps.example.com"})
	if got := a.records(id, data.KindTask); got != first || !a.tableStillCurrent(id, a.storeRev()) {
		t.Fatal("a context write rebuilt the task table")
	}
	mkRec(t, a, data.KindTask, map[string]any{"title": "new task"})
	if a.tableStillCurrent(id, a.storeRev()) {
		t.Fatal("a task write left the task table current")
	}
	if got := a.records(id, data.KindTask); len(got.Rows) != len(first.Rows)+1 {
		t.Fatalf("rows %d after a task write, want %d", len(got.Rows), len(first.Rows)+1)
	}
}

// A slow table keeps its rows through writes made outside the user's
// commands until tables.slowRefreshSeconds is over; a command that writes
// rebuilds it at once, and 0 rebuilds on every change.
func TestSlowTableRefreshGap(t *testing.T) {
	a, _ := demo(t)
	const id = "slow-tasks"
	a.records(id, data.KindTask)
	slow := func() {
		deps := a.nav.tableDeps[id]
		deps.cost, deps.built = time.Second, a.now()
		a.nav.tableDeps[id] = deps
	}
	slow()
	mkRec(t, a, data.KindTask, map[string]any{"title": "written elsewhere"})
	if !a.tableStillCurrent(id, a.storeRev()) {
		t.Fatal("a slow table was rebuilt within the refresh gap")
	}
	a.nav.commandWrites++
	if a.tableStillCurrent(id, a.storeRev()) {
		t.Fatal("a command's own write did not rebuild the slow table")
	}
	a.nav.commandWrites--
	a.cfg.userSettings[SetTablesSlowRefreshSeconds] = 0
	a.reloadSettings()
	if a.tableStillCurrent(id, a.storeRev()) {
		t.Fatal("refresh gap 0 kept a stale table")
	}
}

// The page catalog (and the tables keyed on its generation) is read again
// only when page records change, not on every store write.
func TestPageCatalogFollowsPageWritesOnly(t *testing.T) {
	a, _ := demo(t)
	a.refreshPageData()
	gen := a.pageData.generation
	mkRec(t, a, data.KindContext, map[string]any{"title": "not a page", "value": "https://catalog.example.com"})
	if a.refreshPageData(); a.pageData.generation != gen {
		t.Fatalf("a context write re-resolved the page catalog: generation %d -> %d", gen, a.pageData.generation)
	}
	mkRec(t, a, data.KindPage, map[string]any{"title": "a page"})
	if a.refreshPageData(); a.pageData.generation == gen {
		t.Fatal("a page write left the page catalog as it was")
	}
}
