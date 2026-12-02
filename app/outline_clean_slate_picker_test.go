package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

type cleanSlatePickerFixture struct {
	app                          *App
	driver                       *Driver
	store                        *data.Store
	projA, projB, kidA1, grandA1 *data.Record
}

func setupCleanSlatePickerFixture(t *testing.T) cleanSlatePickerFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	seed := core.Actor{Kind: "system", ID: "seed"}
	mk := func(title string, order int64, parent *data.Record) *data.Record {
		fields := map[string]any{"title": title, "workStatus": "todo", "order": order}
		if parent != nil {
			fields["parent"] = parent.Ref()
		}
		rec, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: fields}, seed)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	f := cleanSlatePickerFixture{store: store}
	f.projA = mk("Proj Alpha", 1, nil)
	f.kidA1 = mk("Kid Aone", 1, f.projA)
	f.grandA1 = mk("Grand Aone", 1, f.kidA1)
	mk("Kid Atwo", 2, f.projA)
	f.projB = mk("Proj Beta", 2, nil)

	a, err := New(store, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	enableLegacyPagesForTest(a, SpacePanes)
	f.app, f.driver = a, NewDriver(a, 120, 32)
	return f
}

func (f cleanSlatePickerFixture) pick(t *testing.T, id string) {
	t.Helper()
	pm := f.app.topPicker()
	if pm == nil {
		t.Fatalf("no picker on top to pick %q from (modal=%q)", id, f.app.Modal())
	}
	selectPickerItemByID(pm.Model(), id)
	f.app.viewMemo.overlayGen++
}

// blankCleanSlateForTest switches the project-first picker off so b opens the
// instant blank canvas these tests cover.
func blankCleanSlateForTest(a *App) {
	a.cfg.userSettings[SetOutlineCleanSlateProjectPicker] = false
	a.reloadSettings()
	a.applySettings()
}

func frameHasAll(frame string, wants ...string) bool {
	for _, w := range wants {
		if !strings.Contains(frame, w) {
			return false
		}
	}
	return true
}

func TestCleanSlateStartsFromNestedProjectPicker(t *testing.T) {
	if rep, err := CheckBindings(""); err != nil || len(rep.Errors) != 0 {
		t.Fatalf("CheckBindings(\"\") err=%v errors=%+v", err, rep.Errors)
	}
	f := setupCleanSlatePickerFixture(t)
	a, d := f.app, f.driver

	// b opens the nested picker on the list of projects; nothing starts yet.
	d.Keys("b")
	if a.Modal() != cleanSlatePickerID || a.isCleanSlateActive(data.KindTask, outlineTree) {
		t.Fatalf("b: modal=%q cleanSlate=%v, want project picker and no slate yet", a.Modal(), a.isCleanSlateActive(data.KindTask, outlineTree))
	}
	var ids []string
	for _, it := range a.topPicker().Model().Items {
		ids = append(ids, it.ID)
	}
	if want := []string{f.projA.ID, f.projB.ID, cleanSlatePickBlankID}; strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("picker rows = %v, want %v", ids, want)
	}

	// enter on a project starts the clean slate rooted at it.
	f.pick(t, f.projA.ID)
	d.Keys("enter")
	if a.Modal() != "outline" || a.Mode() != ModeOutlineEdit || !a.isCleanSlateActive(data.KindTask, outlineTree) {
		t.Fatalf("after pick: modal=%q mode=%q cleanSlate=%v", a.Modal(), a.Mode(), a.isCleanSlateActive(data.KindTask, outlineTree))
	}
	if ed := a.trees.activeEdit(); ed == nil || ed.ParentID != f.projA.ID || ed.Value() != "" {
		t.Fatalf("draft should be an empty child of the picked project, got %+v", ed)
	}
	frame := d.Frame()
	if !frameHasAll(frame, "Proj Alpha", "clean slate") || strings.Contains(frame, "Kid Aone") || strings.Contains(frame, "Proj Beta") {
		t.Fatalf("slate should show only the picked project:\n%s", frame)
	}
	d.Type("Fresh idea")
	d.Keys("esc")
	all, _ := f.store.Query(data.Query{Kind: data.KindTask})
	found := false
	for _, rec := range all.Items {
		if rec.Text("title") != "Fresh idea" {
			continue
		}
		found = true
		if p, ok := rec.RefField("parent"); !ok || p.ID != f.projA.ID {
			t.Fatalf("Fresh idea parent = %+v, want project %q", p, f.projA.ID)
		}
	}
	if !found {
		t.Fatal("typed item was not saved under the picked project")
	}

	// Re-picking the same project starts fresh: what was just added is hidden.
	d.Keys("b")
	f.pick(t, f.projA.ID)
	d.Keys("enter")
	if frame = d.Frame(); !strings.Contains(frame, "Proj Alpha") || strings.Contains(frame, "Fresh idea") {
		t.Fatalf("re-picking the project should hide the item added before:\n%s", frame)
	}
	d.Keys("ctrl+c")

	// b again switches: drill into the project, step back, drill, pick an item.
	d.Keys("b")
	f.pick(t, f.projA.ID)
	d.Keys("l")
	if pm := a.topPicker().Model(); pm.Depth() != 1 || !strings.Contains(pm.Title, "Proj Alpha") {
		t.Fatalf("l did not drill into the project: depth=%d title=%q", pm.Depth(), pm.Title)
	}
	d.Keys("h")
	if got := len(a.topPicker().Model().Items); got != 3 {
		t.Fatalf("h did not step back to the projects: %d rows", got)
	}
	d.Keys("l")
	f.pick(t, f.kidA1.ID)
	d.Keys("enter")
	if ed := a.trees.activeEdit(); a.Modal() != "outline" || ed == nil || ed.ParentID != f.kidA1.ID {
		t.Fatalf("drilled pick: modal=%q draft=%+v, want a child of %q", a.Modal(), ed, f.kidA1.ID)
	}
	frame = d.Frame()
	if !frameHasAll(frame, "Proj Alpha", "Kid Aone") || strings.Contains(frame, "Kid Atwo") || strings.Contains(frame, "Grand Aone") || strings.Contains(frame, "Fresh idea") {
		t.Fatalf("slate should show only the path to the picked item:\n%s", frame)
	}

	// Leaving the slate brings the full tree back.
	d.Keys("ctrl+c", "esc")
	if a.isCleanSlateActive(data.KindTask, outlineTree) {
		t.Fatal("esc should exit the clean slate")
	}
	if frame = d.Frame(); !frameHasAll(frame, "Proj Alpha", "Proj Beta", "Kid Atwo", "Grand Aone") {
		t.Fatalf("full tree not restored after exiting the slate:\n%s", frame)
	}
}

func TestCleanSlateProjectPickerBlankRowAndOptOut(t *testing.T) {
	f := setupCleanSlatePickerFixture(t)
	a, d := f.app, f.driver
	wantBlank := func(step string) {
		t.Helper()
		ed := a.trees.activeEdit()
		if a.Modal() != "outline" || ed == nil || ed.ParentID != "" || ed.Depth != 0 {
			t.Fatalf("%s: modal=%q draft=%+v, want a blank top-level draft", step, a.Modal(), ed)
		}
		if frame := d.Frame(); strings.Contains(frame, "Proj Alpha") || strings.Contains(frame, "Proj Beta") {
			t.Fatalf("%s: blank slate leaked projects:\n%s", step, frame)
		}
	}

	d.Keys("b")
	f.pick(t, cleanSlatePickBlankID)
	d.Keys("enter")
	wantBlank("No project row")
	d.Keys("ctrl+c", "q")
	if a.Modal() != "" {
		t.Fatalf("outline should be closed before the opt-out half, modal=%q", a.Modal())
	}

	blankCleanSlateForTest(a)
	d.Keys("b")
	wantBlank("opt-out")
}
