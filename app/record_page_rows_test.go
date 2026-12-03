package app

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
)

// recordPageFieldRows are the field rows (value cells, in drawing order) of
// the record page open in the modal, and each row's label.
func recordPageFieldRows(a *App) (ids, labels []string) {
	page := a.recordPage(*a.nav.recordPageRef, "", 0)
	for _, f := range ui.Focusables(page, nil) {
		if !strings.HasPrefix(f.ID, "show.prop.") && !strings.HasPrefix(f.ID, "show.field.") {
			continue
		}
		label, _ := page.Find(f.ID).Facts["label"].(string)
		ids, labels = append(ids, f.ID), append(labels, label)
	}
	return ids, labels
}

// frameRowOf is the frame line that draws the field row labelled label
// inside the record page modal ("┃" border, then the row's margin), -1 when
// none does. A line drawing a longer label of labels that starts with this
// one ("Queue name" for "Queue") is not it.
func frameRowOf(lines []string, label string, labels ...string) int {
	for i, line := range lines {
		if !strings.Contains(line, "┃   "+label+" ") {
			continue
		}
		longer := false
		for _, other := range labels {
			longer = longer || (len(other) > len(label) && strings.HasPrefix(other, label+" ") && strings.Contains(line, "┃   "+other+" "))
		}
		if !longer {
			return i
		}
	}
	return -1
}

// assertRecordPageDrawsEveryFieldRow walks the open record page's field rows
// with j, as the owner does, and checks each focused row is drawn with the
// next field row on the line right under it (the scroll margin), so every
// row the page declares is reachable and seen, never a page of one row with
// blank lines under it.
func assertRecordPageDrawsEveryFieldRow(t *testing.T, a *App, d *Driver) {
	t.Helper()
	ids, labels := recordPageFieldRows(a)
	if len(ids) < 10 {
		t.Fatalf("the record page declares only %d field rows: %v", len(ids), ids)
	}
	last := recordPagePrefix + ids[len(ids)-1]
	d.Keys("g", "g")
	for i := 0; i < len(ids)+8 && a.Focus() != last; i++ {
		d.Keys("j")
		k := slicesIndex(ids, strings.TrimPrefix(a.Focus(), recordPagePrefix))
		if k < 0 {
			continue
		}
		frame := d.Frame()
		lines := strings.Split(frame, "\n")
		row := frameRowOf(lines, labels[k], labels...)
		if row < 0 {
			t.Fatalf("focused field row %q (%s) is not drawn:\n%s", labels[k], ids[k], frame)
		}
		if k+1 < len(ids) && frameRowOf(lines, labels[k+1], labels...) != row+1 {
			t.Fatalf("field row %q is not drawn right under the focused %q:\n%s", labels[k+1], labels[k], frame)
		}
	}
	if a.Focus() != last {
		t.Fatalf("j never reached the last field row %s (focus %q)", last, a.Focus())
	}
}

func slicesIndex(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// The record page draws every field row, one line each, at the owner's
// screen size: opened with e from the Project Portal (a project with
// subtasks, documents and notes) and from a noun index (a note). Each row
// of [name cell, value cell] is one line; before ochazuke's fix the field
// stack and the relation sections split the scroll's height evenly and the
// page drew a few field rows, or one, over blank lines (2026-12-03).
// Then a field is edited from the page: Status through its picker.
func TestRecordPageDrawsEveryFieldRow(t *testing.T) {
	a, _ := demo(t)
	d := NewDriver(a, 200, 55)

	// The Project Portal: the focused project's record page.
	d.Keys("j", "e")
	if a.Modal() != recordPageModalID || a.nav.recordPageRef == nil || a.nav.recordPageRef.Kind != data.KindTask {
		t.Fatalf("e on the Project Portal did not open a project's record page: modal %q ref %v", a.Modal(), a.nav.recordPageRef)
	}
	project := *a.nav.recordPageRef
	assertRecordPageDrawsEveryFieldRow(t, a, d)

	// Edit from the page: Status picks done, the store has it, the page
	// stays open and draws it.
	focusRecordPageRow(t, a, d, "show.prop.workStatus")
	d.Keys("enter")
	if a.Modal() != recordFieldEnumModalID {
		t.Fatalf("enter on Status opened %q", a.Modal())
	}
	selectPickerItemByID(a.topPicker().Model(), "done")
	d.Keys("enter")
	if got := data.Text(fieldOf(t, a, project, "workStatus")); got != "done" || a.Modal() != recordPageModalID {
		t.Fatalf("workStatus = %q, modal %q", got, a.Modal())
	}
	lines := strings.Split(d.Frame(), "\n")
	if row := frameRowOf(lines, "Status"); row < 0 || !strings.Contains(lines[row], "done") {
		t.Fatalf("the Status row does not show done:\n%s", strings.Join(lines, "\n"))
	}
	d.Keys("esc")

	// A noun index: the first note's record page.
	openIndexPage(t, a, d, data.KindNote)
	d.Keys("e")
	if a.Modal() != recordPageModalID || a.nav.recordPageRef.Kind != data.KindNote {
		t.Fatalf("e on the notes index did not open a note's record page: modal %q ref %v", a.Modal(), a.nav.recordPageRef)
	}
	assertRecordPageDrawsEveryFieldRow(t, a, d)
}
