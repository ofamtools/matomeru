package app

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// fieldEditFixture is a demo app with two fresh tasks, the first one's
// record page open in the record page modal.
func fieldEditFixture(t *testing.T, field string) (*App, *Driver, core.Ref, core.Ref) {
	t.Helper()
	a, d := demo(t)
	mk := func(title string) core.Ref {
		rec, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": title, "repo": "first line"}}, User)
		if err != nil {
			t.Fatal(err)
		}
		return rec.Ref()
	}
	ref, other := mk("Inline edit subject"), mk("Inline edit other")
	a.Shell.State = a.openRecordPage(a.State(), ref, field)
	_ = d.Frame()
	return a, d, ref, other
}

func fieldOf(t *testing.T, a *App, ref core.Ref, field string) any {
	t.Helper()
	rec, err := a.Store.Get(ref)
	if err != nil {
		t.Fatal(err)
	}
	return rec.MergedFields()[field]
}

func focusRecordPageRow(t *testing.T, a *App, d *Driver, id string) {
	t.Helper()
	if a.Modal() != recordPageModalID {
		t.Fatalf("record page modal not on top: %v", a.modals.IDs())
	}
	// Walk there as a user does: from the top, one row at a time.
	d.Keys("g", "g")
	for i := 0; i < 400 && a.Focus() != recordPagePrefix+id; i++ {
		d.Keys("j")
	}
	if a.Focus() != recordPagePrefix+id {
		t.Fatalf("the record page draws no row %q (focus %q)", id, a.Focus())
	}
	a.viewMemo.overlayGen++
	_ = d.Frame()
}

// Text: enter opens the inline editor on the row, typing and enter save one
// patch, u undoes it; esc cancels without writing.
func TestRecordPageInlineTextCommitAndUndo(t *testing.T) {
	a, d, ref, _ := fieldEditFixture(t, "repo")
	d.Keys("enter")
	d.Type("discard me")
	d.Keys("esc")
	if got := data.Text(fieldOf(t, a, ref, "repo")); got != "first line" || a.fieldEdit != nil {
		t.Fatalf("esc should cancel: repo %q edit %+v", got, a.fieldEdit)
	}
	if a.Modal() != recordPageModalID || a.Mode() != ModeRecordPage {
		t.Fatalf("esc in the editor should leave the page open: modal %q mode %q", a.Modal(), a.Mode())
	}

	d.Keys("enter")
	if a.Mode() != ModeFieldEdit || a.fieldEdit == nil || a.fieldEdit.row != "repo" {
		t.Fatalf("enter on repo: mode %q edit %+v", a.Mode(), a.fieldEdit)
	}
	root := a.View(a.State())
	if n := root.Find(a.Focus()); n == nil || n.Facts["editing"] != true {
		t.Fatalf("focused node %q is not the inline editor", a.Focus())
	}
	d.Type(" more")
	d.Keys("shift+enter")
	d.Type("second")
	d.Keys("enter")
	if got := data.Text(fieldOf(t, a, ref, "repo")); got != "first line more\nsecond" {
		t.Fatalf("repo = %q", got)
	}
	if a.Mode() != ModeRecordPage || a.fieldEdit != nil {
		t.Fatalf("after commit: mode %q edit %+v", a.Mode(), a.fieldEdit)
	}
	d.Keys("u")
	if got := data.Text(fieldOf(t, a, ref, "repo")); got != "first line" {
		t.Fatalf("after u: repo = %q", got)
	}
}

// Enum: enter opens the enum picker over the page; a pick writes the value.
func TestRecordPageEnumPick(t *testing.T) {
	a, d, ref, _ := fieldEditFixture(t, "priority")
	d.Keys("enter")
	if a.Modal() != recordFieldEnumModalID {
		t.Fatalf("enter on priority opened %q", a.Modal())
	}
	selectPickerItemByID(a.topPicker().Model(), "P1")
	d.Keys("enter")
	if got := data.Text(fieldOf(t, a, ref, "priority")); got != "P1" || a.Modal() != recordPageModalID {
		t.Fatalf("priority = %q, modal %q", got, a.Modal())
	}
}

// Bool fields and two-state properties are badges: space toggles them.
func TestRecordPageToggleBadges(t *testing.T) {
	a, d, ref, _ := fieldEditFixture(t, "forAgent")
	root := a.View(a.State())
	if n := root.Find(a.Focus()); n == nil || n.Facts["toggle"] != true || n.Facts["on"] != false {
		t.Fatalf("forAgent row should be an off toggle: %+v", n)
	}
	d.Keys("space")
	if fieldOf(t, a, ref, "forAgent") != true {
		t.Fatalf("space did not turn forAgent on: %v", fieldOf(t, a, ref, "forAgent"))
	}
	d.Keys("enter")
	if v := fieldOf(t, a, ref, "forAgent"); v == true {
		t.Fatalf("enter did not turn forAgent off: %v", v)
	}
	focusRecordPageRow(t, a, d, "show.prop."+data.ColStarStatus)
	d.Keys("space")
	if rec, _ := a.Store.Get(ref); !rec.IsStarred() {
		t.Fatal("space on the Star row did not star the record")
	}
	focusRecordPageRow(t, a, d, "show.prop."+data.ColPinStatus)
	d.Keys("space")
	if st, _ := a.Store.WorkspaceStatusValues(ref); st[data.ColPinStatus] != data.PinPinned {
		t.Fatalf("space on the Pin row: %v", st)
	}
}

// Ref fields open the ref picker (set, X clears); relation sections add and
// remove related records through it (+).
func TestRecordPageRefPickerAndRelations(t *testing.T) {
	a, d, ref, other := fieldEditFixture(t, "parent")
	d.Keys("enter")
	if a.Modal() != recordFieldRefModalID || a.topPicker().Model().Depth() != 1 {
		t.Fatalf("enter on parent: modal %q", a.Modal())
	}
	selectPickerItemByID(a.topPicker().Model(), other.ID)
	d.Keys("enter")
	if r, ok := data.AsRef(fieldOf(t, a, ref, "parent")); !ok || r != other {
		t.Fatalf("parent = %v, want %v", fieldOf(t, a, ref, "parent"), other)
	}
	d.Keys("esc", "X")
	if v := fieldOf(t, a, ref, "parent"); v != nil {
		t.Fatalf("X should clear parent, got %v", v)
	}
	for i := 0; i < 4 && a.Modal() != recordPageModalID; i++ {
		d.Keys("esc") // steps out to the kinds, then closes (past the esc guard)
	}
	if a.Modal() != recordPageModalID {
		t.Fatalf("esc should walk back to the record page, modal %q", a.Modal())
	}

	snap, err := a.Store.LoadShowSnapshot(ref)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(snap.Sections, func(s data.ShowSection) bool { return s.RelKind == "split_from" })
	if i < 0 {
		t.Fatal("no split_from section on the task page")
	}
	focusRecordPageRow(t, a, d, "show.rel."+snap.Sections[i].Key) // the relation's row in the field list
	d.Keys("+")
	if a.Modal() != recordFieldRefModalID {
		t.Fatalf("+ on the relation row opened %q", a.Modal())
	}
	selectPickerItemByID(a.topPicker().Model(), other.ID)
	d.Keys("enter")
	linked := func() bool {
		snap, _ := a.Store.LoadShowSnapshot(ref)
		for _, sec := range snap.Sections {
			for _, l := range sec.Links {
				if sec.RelKind == "split_from" && l.Ref == other {
					return true
				}
			}
		}
		return false
	}
	if !linked() {
		t.Fatal("pick did not relate the record")
	}
	d.Keys("esc", "X")
	if linked() {
		t.Fatal("X did not unrelate the record")
	}
}

// show.inlineEdit off: enter on a field opens the edit form (lane A's row).
func TestRecordPageInlineEditOptOut(t *testing.T) {
	for _, on := range []bool{true, false} {
		a, d, _, _ := fieldEditFixture(t, "repo")
		setAppSetting(a, SetShowInlineEdit, on)
		d.Keys("enter")
		if inline := a.fieldEdit != nil; inline != on {
			t.Fatalf("show.inlineEdit=%v: inline editor open=%v (modal %q)", on, inline, a.Modal())
		}
		if !on && a.activeRecordForm() == nil {
			t.Fatalf("show.inlineEdit=false: enter should open the edit form, modal %q", a.Modal())
		}
	}
}
