package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// archivedExtensions counts archived extensions in the demo store.
func archivedExtensions(a *App) int {
	n := 0
	for _, r := range a.tableCandidates(data.KindExtension) {
		if rec, _ := a.Store.Get(r.Ref()); rec.IsArchived() {
			n++
		}
	}
	return n
}

// confirm.archive: the archive key asks first; y archives, n leaves the
// record active, a selection asks once and names the count, and the setting
// off archives at once.
func TestConfirmArchiveAsksThenArchives(t *testing.T) {
	a, d := demo(t)
	d.Keys("3")
	before := len(a.tableCandidates(data.KindExtension))

	d.Keys("a")
	if a.Modal() != "confirm" || !strings.Contains(d.Frame(), "Archive \"") {
		t.Fatalf("a did not open the archive confirmation: modal=%q\n%s", a.Modal(), d.Frame())
	}
	t.Logf("confirmation frame:\n%s", d.Frame())
	if archivedExtensions(a) != 0 {
		t.Fatal("archived before confirming")
	}

	d.Keys("n")
	if a.Modal() != "" || archivedExtensions(a) != 0 {
		t.Fatalf("cancel changed something: modal=%q archived=%d", a.Modal(), archivedExtensions(a))
	}

	d.Keys("a", "y")
	if a.Modal() != "" || archivedExtensions(a) != 1 {
		t.Fatalf("confirm did not archive exactly one: modal=%q archived=%d status=%q", a.Modal(), archivedExtensions(a), a.Status())
	}
	if len(a.tableCandidates(data.KindExtension)) < before-1 {
		t.Fatalf("more than one extension left the list")
	}
}

func TestConfirmArchiveSelectionAsksOnceWithCount(t *testing.T) {
	a, d := demo(t)
	d.Keys("3", "v", "j", "a")
	if a.Modal() != "confirm" || !strings.Contains(d.Frame(), "Archive 2 records?") {
		t.Fatalf("selection did not ask once with the count: modal=%q\n%s", a.Modal(), d.Frame())
	}
	d.Keys("y")
	if archivedExtensions(a) != 2 {
		t.Fatalf("selection archived %d, want 2 (status=%q)", archivedExtensions(a), a.Status())
	}
}

func TestConfirmArchiveSettingOffArchivesAtOnce(t *testing.T) {
	a, d := demo(t)
	setSettingForTest(t, a, SetConfirmArchive, false)
	d.Keys("3", "a")
	if a.Modal() != "" || archivedExtensions(a) != 1 {
		t.Fatalf("confirm.archive=false did not archive at once: modal=%q archived=%d", a.Modal(), archivedExtensions(a))
	}
}

// A programmatic archive (explicit target, no key source) and restore never ask.
func TestConfirmArchiveProgrammaticAndRestoreDoNotAsk(t *testing.T) {
	a, _ := demo(t)
	ref := a.tableCandidates(data.KindExtension)[0].Ref()
	step := func(id string) {
		a.Shell.State = a.Engine.Step(a.State(), nil, core.CommandEvent{Command: core.Command{ID: id, Target: &ref, Actor: User}}).State
	}
	step("record.archive")
	if rec, _ := a.Store.Get(ref); !rec.IsArchived() || a.Modal() != "" {
		t.Fatalf("explicit-target archive asked or failed: modal=%q", a.Modal())
	}
	step("record.restore")
	if rec, _ := a.Store.Get(ref); rec.IsArchived() || a.Modal() != "" {
		t.Fatalf("restore asked or failed: modal=%q", a.Modal())
	}
}

// The record page and the Project Portal nav go through the same prompt.
func TestConfirmArchiveOnRecordPageAndPortalNav(t *testing.T) {
	a, d, ref, _ := fieldEditFixture(t, "repo")
	d.Keys("a")
	if a.Modal() != "confirm" {
		t.Fatalf("a on the record page did not ask: modal=%q status=%q", a.Modal(), a.Status())
	}
	d.Keys("n")
	if rec, _ := a.Store.Get(ref); rec.IsArchived() {
		t.Fatal("cancel on the record page archived the record")
	}

	f := setupNavTreeFixture(t)
	lane := mkRec(t, f.app, data.KindLane, map[string]any{"title": "Zebra lane", "laneStatus": "running", "task": f.parentTask.Ref()})
	f.driver.Keys("P")
	for i := 0; i < 20 && f.app.Focus() != projectNavPrefix+"lanes"; i++ {
		f.driver.Keys("j")
	}
	f.driver.Keys("l", "enter")
	setSettingForTest(t, f.app, SetConfirmArchive, true)
	f.driver.Keys("a")
	if f.app.Modal() != "confirm" {
		t.Fatalf("a in the Project Portal nav did not ask: modal=%q status=%q", f.app.Modal(), f.app.Status())
	}
	if rec, _ := f.app.Store.Get(lane.Ref()); rec.IsArchived() {
		t.Fatal("lane archived before confirming")
	}
	f.driver.Keys("y")
	if rec, _ := f.app.Store.Get(lane.Ref()); !rec.IsArchived() {
		t.Fatalf("y did not archive the lane: status=%q", f.app.Status())
	}
}
