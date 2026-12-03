package app

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
)

// zfSearchTasks adds n tasks whose titles are n more distinct values of the
// title field; the last one sorts after every other title.
func zfSearchTasks(t *testing.T, a *App, n int) string {
	t.Helper()
	last := ""
	for i := 1; i <= n; i++ {
		last = fmt.Sprintf("zz value %02d", i)
		mkRec(t, a, data.KindTask, map[string]any{"title": last})
	}
	return last
}

// A field with no more values than the chip limit keeps its one-key chips;
// "/" still opens the value search on it, and esc gives the chips back.
func TestZeroFieldValueChipsUpToTheLimit(t *testing.T) {
	a, d := demoLegacy(t)
	d.Keys("2", "g", "t", "f")
	d.Keys(zfKeys(t, a, zfVerbField, "workStatus")...)
	m, _ := a.activeZeroFieldModal()
	if n := len(chips(m.actions(), zfRowValue)); n == 0 || n > defaultZeroFieldValueChipLimit {
		t.Fatalf("workStatus shows %d value chips, want 1..%d", n, defaultZeroFieldValueChipLimit)
	}
	if a.Mode() != ModeZeroField || m.valueSearch() != nil {
		t.Fatalf("a field under the limit opened the value search: mode %q", a.Mode())
	}

	d.Keys("/")
	if a.Mode() != ModeZeroFieldInput || len(chips(m.actions(), zfRowValue)) != 0 {
		t.Fatalf("/ did not focus the value search: mode %q", a.Mode())
	}
	d.Keys("d", "o", "n", "enter", "esc")
	if a.Mode() != ModeZeroField || len(chips(m.actions(), zfRowValue)) == 0 {
		t.Fatalf("esc did not return to the chips: mode %q", a.Mode())
	}
	if !m.draft.ActiveValues("workStatus")["done"] {
		t.Fatalf("enter did not toggle the searched value: %+v", m.draft.Query.Tokens)
	}
	d.Keys("esc")
}

// A field with more values than chips gets the value search: selecting it
// focuses the input, typing reaches a value no chip ever showed, enter puts
// it in the filter, esc leaves the input and the next esc applies.
func TestZeroFieldValueSearchReachesEveryValue(t *testing.T) {
	a, d := demoLegacy(t)
	last := zfSearchTasks(t, a, 25)
	d.Keys("2", "g", "t", "f")
	d.Keys(zfKeys(t, a, zfVerbField, "title")...)
	m, _ := a.activeZeroFieldModal()
	pm := m.valueSearch()
	if pm == nil || a.Mode() != ModeZeroFieldInput || a.State().ActiveFrame().FocusID != m.FocusID() {
		t.Fatalf("selecting a field with more than %d values did not focus the value search: mode %q", defaultZeroFieldValueChipLimit, a.Mode())
	}
	total := len(pm.Items)
	if total < 25 || total != len(data.FieldOptions(m.schema, "title", m.records, 0)) || len(chips(m.actions(), zfRowValue)) != 0 {
		t.Fatalf("the value search offers %d values and %d chips", total, len(chips(m.actions(), zfRowValue)))
	}
	if frame := d.Frame(); !strings.Contains(frame, fmt.Sprintf("%d of %d values", total, total)) {
		t.Fatalf("no match count in the frame:\n%s", frame)
	}

	// Motions move the highlight; the keys they are bound to stay out of the query.
	d.Keys("down", "ctrl+n", "up", "ctrl+p", "down")
	if pm.SelectedIdx != 1 || pm.Query != "" {
		t.Fatalf("motions left the highlight on %d with query %q", pm.SelectedIdx, pm.Query)
	}

	// Typing filters every value, by fuzzy match; tab completes the query.
	d.Keys("z", "v", "2", "5")
	if it, ok := pm.Focused(); !ok || it.ID != last || len(pm.Filtered()) != 1 {
		t.Fatalf("typing did not narrow to %q: %+v", last, pm.Filtered())
	}
	d.Keys("tab")
	if pm.Query != last {
		t.Fatalf("tab completed %q, want %q", pm.Query, last)
	}
	if frame := d.Frame(); !strings.Contains(frame, fmt.Sprintf("1 of %d values", total)) || !strings.Contains(frame, "[ ] "+last) {
		t.Fatalf("the frame does not show the one match unmarked:\n%s", frame)
	}

	// enter toggles it into the clause and keeps the input.
	d.Keys("enter")
	if !m.draft.ActiveValues("title")[last] || a.Mode() != ModeZeroFieldInput {
		t.Fatalf("enter did not add %q and keep the input: mode %q tokens %+v", last, a.Mode(), m.draft.Query.Tokens)
	}
	if frame := d.Frame(); !strings.Contains(frame, "[x] "+last) || !strings.Contains(frame, "1 in filter") {
		t.Fatalf("the picked value is not marked:\n%s", frame)
	}
	// The query is a Readline line: ctrl+u clears it and every value is back.
	d.Keys("ctrl+u")
	if pm.Query != "" || len(pm.Filtered()) != total {
		t.Fatalf("ctrl+u left query %q and %d values", pm.Query, len(pm.Filtered()))
	}

	d.Keys("esc")
	if a.Modal() != zeroFieldModalID || a.Mode() != ModeZeroField {
		t.Fatalf("esc in the input did not return to Zero-Field: %q / %q", a.Modal(), a.Mode())
	}
	d.Keys("esc")
	if a.Modal() != "" {
		t.Fatalf("the second esc did not close: %q", a.Modal())
	}
	frame := d.Frame()
	if !strings.Contains(frame, last) || strings.Contains(frame, "zz value 24") {
		t.Fatalf("the table is not filtered to %q:\n%s", last, frame)
	}
}

// query.zeroFieldValueChipLimit moves the threshold: at or under it chips,
// over it the search; zero always searches.
func TestZeroFieldValueChipLimitSetting(t *testing.T) {
	a, d := demoLegacy(t)
	d.Keys("2", "g", "t", "f")
	m, _ := a.activeZeroFieldModal()
	m.draft.SelectField("workStatus")
	values := len(m.valueOptions())
	for _, tc := range []struct {
		limit  int
		search bool
	}{{values, false}, {values - 1, true}, {0, true}, {len(zfValueHints) + 5, false}} {
		setSettingForTest(t, a, SetZeroFieldValueChipLimit, tc.limit)
		m.search = zeroFieldValueSearch{}
		if got := m.valueSearch() != nil; got != tc.search {
			t.Fatalf("limit %d with %d values: search=%v, want %v", tc.limit, values, got, tc.search)
		}
		if got := len(chips(m.actions(), zfRowValue)); (got == 0) != tc.search {
			t.Fatalf("limit %d with %d values: %d chips", tc.limit, values, got)
		}
	}
	d.Keys("esc")
}
