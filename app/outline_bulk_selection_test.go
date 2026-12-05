package app

import (
	"fmt"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func seedOutlineSiblings(t *testing.T, n int) (*App, *data.Store, []core.Ref) {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	seed := core.Actor{Kind: "system", ID: "seed"}
	parent, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Parent", "workStatus": "todo", "order": int64(1)}}, seed)
	if err != nil {
		t.Fatal(err)
	}
	var refs []core.Ref
	for i := 1; i <= n; i++ {
		r, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": fmt.Sprintf("Kid %02d", i), "parent": parent.Ref(), "workStatus": "todo", "order": int64(i)}}, seed)
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, r.Ref())
	}
	a, err := New(store, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a, store, refs
}

func TestOutlineVisualSelectionQueuesEveryTask(t *testing.T) {
	a, store, kids := seedOutlineSiblings(t, 5)
	d := NewDriver(a, 120, 40)
	d.Keys("2", "T")
	if a.Modal() != "outline" {
		t.Fatalf("outline not open: %q", a.Modal())
	}
	a.trees.outlineModel().Reveal(kids[0].ID)
	d.Keys("v", "j", "j", "j", "w")
	for i, ref := range kids {
		rec, _ := store.Get(ref)
		got := rec.Text("agentStatus")
		want := data.AgentStatusQueued
		if i == 4 {
			want = data.AgentStatusNone
		}
		if got != want {
			t.Errorf("kid %d agentStatus=%q want %q (status %q)", i+1, got, want, a.status)
		}
	}
}

// TestRecordActionsPickerActsOnVisualSelection: an action picked from the
// record actions picker (;) on a row of a live visual range acts on every
// selected record, like the same verb's key does.
func TestRecordActionsPickerActsOnVisualSelection(t *testing.T) {
	a, store, kids := seedOutlineSiblings(t, 5)
	d := NewDriver(a, 120, 40)
	d.Keys("2", "T")
	a.trees.outlineModel().Reveal(kids[0].ID)
	d.Keys("v", "j", "j", "j", ";", "enter", "/")
	d.Type("star")
	t.Logf("frame:\n%s", d.Frame())
	d.Keys("enter")
	t.Logf("after enter modal=%q mode=%q status=%q", a.Modal(), a.Mode(), a.status)
	for i, ref := range kids {
		rec, _ := store.Get(ref)
		if want := i < 4; rec.IsStarred() != want {
			t.Errorf("kid %d starred=%v want %v", i+1, rec.IsStarred(), want)
		}
	}
}

// TestOutlineStatusCycleReverses: S steps the status back, so s then S over
// a visual range leaves every task as it was.
func TestOutlineStatusCycleReverses(t *testing.T) {
	a, store, kids := seedOutlineSiblings(t, 3)
	d := NewDriver(a, 120, 40)
	d.Keys("2", "T")
	a.trees.outlineModel().Reveal(kids[0].ID)
	d.Keys("v", "j", "s", "v", "k", "S")
	for _, ref := range kids {
		if rec, _ := store.Get(ref); rec.Text("workStatus") != "todo" {
			t.Fatalf("%s workStatus=%q after s then S, want todo (status %q)", rec.Text("title"), rec.Text("workStatus"), a.status)
		}
	}
}

// TestRecordActionsArchiveOverSelectionAsksOnce: archive picked from ; over
// a visual range asks once and archives every selected task.
func TestRecordActionsArchiveOverSelectionAsksOnce(t *testing.T) {
	a, store, kids := seedOutlineSiblings(t, 5)
	setSettingForTest(t, a, SetArchiveAnimation, false)
	d := NewDriver(a, 120, 40)
	d.Keys("2", "T")
	a.trees.outlineModel().Reveal(kids[0].ID)
	d.Keys("v", "j", "j", "j", ";", "enter", "/")
	d.Type("archive")
	d.Keys("enter")
	if a.Modal() != "confirm" {
		t.Fatalf("archive over 4 did not ask: modal=%q status=%q", a.Modal(), a.status)
	}
	d.Keys("y")
	for i, ref := range kids {
		rec, _ := store.Get(ref)
		if want := i < 4; rec.IsArchived() != want {
			t.Errorf("kid %d archived=%v want %v", i+1, rec.IsArchived(), want)
		}
	}
}
