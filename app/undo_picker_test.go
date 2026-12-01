package app

import (
	"strconv"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// changeFixture writes change set A (title and notes) and a later B (title).
func changeFixture(t *testing.T, a *App) (core.Ref, int64) {
	t.Helper()
	rec, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "first"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	_, cs, err := a.Store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: map[string]any{"title": "second", "notes": "added"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: map[string]any{"title": "third"}}, User); err != nil {
		t.Fatal(err)
	}
	return rec.Ref(), cs.Number
}

// The change verbs through the engine: undo_to takes back A and the later
// B; redo of A's undo puts A's changes back; the source shows the states.
func TestChangeVerbs(t *testing.T) {
	a, _ := demo(t)
	ref, n := changeFixture(t, a)
	step := func(id string) {
		a.Shell.State = a.Engine.Step(a.State(), nil, core.CommandEvent{Command: core.Command{ID: id, Args: map[string]any{"number": n}, Actor: User}}).State
	}
	step(CmdChangeUndoTo)
	if got, _ := a.Store.Get(ref); got.Text("title") != "first" || got.Fields["notes"] != nil {
		t.Fatalf("after undo_to: %v (status %q)", got.Fields, a.Status())
	}
	recs, err := a.changeRecords(KindChange)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if r.ID == strconv.FormatInt(n, 10) && r.Text("state") != ChangeUndone {
			t.Fatalf("change #%d state = %q", n, r.Text("state"))
		}
	}
	step(CmdChangeRedo)
	if got, _ := a.Store.Get(ref); got.Text("title") != "second" || got.Fields["notes"] != "added" {
		t.Fatalf("after redo: %v (status %q)", got.Fields, a.Status())
	}
}

// g - opens the undo picker; enter undoes the focused change alone and keeps
// the later title. undo.pickerStaysOpen decides whether the picker stays.
func TestUndoPicker(t *testing.T) {
	for _, stays := range []bool{true, false} {
		t.Run(strconv.FormatBool(stays), func(t *testing.T) {
			a, d := demo(t)
			setSettingForTest(t, a, SetUndoPickerStaysOpen, stays)
			ref, n := changeFixture(t, a)
			d.Keys("g", "-")
			mod := a.activePicker(undoPickerModalID)
			if mod == nil {
				t.Fatalf("g - did not open the undo picker (status %q)", a.Status())
			}
			pm := mod.Model()
			for i, it := range pm.Filtered() {
				if it.Data == n {
					pm.SelectedIdx = i
				}
			}
			d.Keys("enter")
			got, _ := a.Store.Get(ref)
			if got.Text("title") != "third" || got.Fields["notes"] != nil {
				t.Fatalf("after enter: %v (status %q)", got.Fields, a.Status())
			}
			if open := a.activePicker(undoPickerModalID) != nil; open != stays {
				t.Fatalf("picker open = %v, want %v", open, stays)
			}
		})
	}
}
