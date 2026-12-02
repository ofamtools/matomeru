package app

import (
	"slices"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// TestFormSubmitIsOneUndoStep edits a field and the star, archive and snooze
// statuses in one Edit form submit: it writes one change set, and one undo
// takes every part of it back.
func TestFormSubmitIsOneUndoStep(t *testing.T) {
	a, d := demoLegacy(t)
	setSettingForTest(t, a, SetEditSurface, EditSurfaceForm) // e opens the edit form
	d.Keys("2")
	task := titled(t, a, data.KindTask, "ochazuke-v2")
	d.Keys("g", "g", "e")
	rf := a.activeRecordForm()
	if rf == nil || rf.ref == nil || *rf.ref != task.Ref() {
		t.Fatalf("edit form = %+v", rf)
	}
	fm := rf.Model()
	for _, name := range []string{data.ColStarStatus, data.ColArchiveStatus, data.ColSnoozedUntil} {
		if !slices.ContainsFunc(fm.Specs, func(sp core.ParamSpec) bool { return sp.Name == name }) {
			t.Fatalf("edit form does not show %s", name)
		}
	}
	before, _ := a.Store.LatestChangeSetNumber()
	values := map[string]any{}
	for k, v := range fm.Values {
		values[k] = v
	}
	values["title"] = "ochazuke-v3"
	values[data.ColStarStatus] = data.StarStarred
	values[data.ColArchiveStatus] = data.ArchiveArchived
	values[data.ColSnoozedUntil] = "2030-01-02 09:00"
	if !a.submitForm(rf, values) {
		t.Fatalf("submit refused: %q", a.Status())
	}
	after, _ := a.Store.LatestChangeSetNumber()
	if after != before+1 {
		t.Fatalf("submit wrote %d change sets, want 1", after-before)
	}
	cur, _ := a.Store.Get(task.Ref())
	want, _ := parseSnoozeTime("2030-01-02 09:00")
	if cur.Text("title") != "ochazuke-v3" || cur.StarStatus != data.StarStarred || cur.ArchiveStatus != data.ArchiveArchived ||
		cur.SnoozedUntil == nil || !cur.SnoozedUntil.Equal(want) {
		t.Fatalf("after submit = %+v", cur)
	}
	if _, err := a.Store.UndoLast(User); err != nil {
		t.Fatal(err)
	}
	cur, _ = a.Store.Get(task.Ref())
	if cur.Text("title") != "ochazuke-v2" || cur.StarStatus != task.StarStatus || cur.ArchiveStatus != task.ArchiveStatus ||
		!sameTime(cur.SnoozedUntil, task.SnoozedUntil) {
		t.Fatalf("one undo left = %+v", cur)
	}
}

func sameTime(x, y *time.Time) bool {
	return (x == nil && y == nil) || (x != nil && y != nil && x.Equal(*y))
}

// Every noun's Edit form shows the workspace statuses (pinStatus,
// markStatus) with their current value, and a submit writes them through the
// store's pinned and marked relations, on and off.
func TestEditFormWritesPinAndMarkStatuses(t *testing.T) {
	a, d := newRouteApp(t, nil)
	setSettingForTest(t, a, SetEditSurface, EditSurfaceForm) // e opens the edit form
	lane := mkRec(t, a, data.KindLane, map[string]any{"title": "Pin me"})
	if _, err := a.Store.Mark(lane.Ref(), User); err != nil {
		t.Fatal(err)
	}
	submit := func(set map[string]any) {
		t.Helper()
		ref := lane.Ref()
		d.Send(core.CommandEvent{Command: core.Command{ID: "record.edit", Target: &ref, Actor: User}})
		rf := a.activeRecordForm()
		if rf == nil {
			t.Fatalf("no edit form (status %q)", a.Status())
		}
		fm := rf.Model()
		if fm.Values[data.ColPinStatus] == nil || fm.Values[data.ColMarkStatus] == nil {
			t.Fatalf("edit form values lack pin/mark statuses: %v", fm.Values)
		}
		values := map[string]any{}
		for k, v := range fm.Values {
			values[k] = v
		}
		for k, v := range set {
			values[k] = v
		}
		if !a.submitForm(rf, values) {
			t.Fatalf("submit refused: %q", a.Status())
		}
	}
	statuses := func() (bool, bool) {
		pinned, _ := a.Store.IsPinned(lane.Ref())
		marked, _ := a.Store.IsMarked(lane.Ref())
		return pinned, marked
	}
	submit(map[string]any{data.ColPinStatus: data.PinPinned, data.ColMarkStatus: data.MarkUnmarked})
	if pinned, marked := statuses(); !pinned || marked {
		t.Fatalf("after pin+unmark: pinned %v marked %v", pinned, marked)
	}
	submit(map[string]any{data.ColPinStatus: data.PinUnpinned})
	if pinned, _ := statuses(); pinned {
		t.Fatal("unpin from the form left the lane pinned")
	}
}
