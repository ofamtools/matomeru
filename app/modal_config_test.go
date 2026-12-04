package app

import (
	"testing"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// ui.pickerDefaultMode, one case per value, over pickers that ignored it
// before: an app picker that asks for its filter line (the tags picker's
// StartInFilter), a plain app picker, the enum picker a form opens (built
// by the library) and the palette. ui.pickerStart's matching row then wins
// over the global value for the one picker it names.
func TestPickerStartSettings(t *testing.T) {
	inFilter := func(a *App, id string) bool {
		t.Helper()
		m := a.modals.Get(id)
		if m == nil {
			t.Fatalf("modal %q is not open", id)
		}
		return m.Mode() == ModePickerFilter
	}
	open := func(a *App, s core.State) core.State {
		s = a.pushModal(s, a.newPickerModal(picker.New("asks", nil), modal.PickerOptions{ID: "asks.filter", StartInFilter: true}))
		s = a.pushModal(s, a.newPickerModal(picker.New("plain", nil), modal.PickerOptions{ID: "plain"}))
		return a.pushModal(s, modal.EnumPicker("form.enum", form.EnumRequest{Field: "f", Choices: []string{"a", "b"}, ItemIndex: -1}, nil))
	}
	for _, c := range []struct {
		mode                           string
		asks, plain, enum, paletteWant bool
	}{
		{PickerDefaultModeNormal, true, false, true, true},
		{PickerDefaultModeAllNormal, false, false, false, false},
		{PickerDefaultModeFilter, true, true, true, true},
	} {
		a, d := demoLegacy(t)
		setSettingForTest(t, a, SetPickerDefaultMode, c.mode)
		open(a, a.State())
		if got := [3]bool{inFilter(a, "asks.filter"), inFilter(a, "plain"), inFilter(a, "form.enum")}; got != [3]bool{c.asks, c.plain, c.enum} {
			t.Errorf("%s: start in filter (asks, plain, enum) = %v, want %v", c.mode, got, [3]bool{c.asks, c.plain, c.enum})
		}
		a.Shell.State = a.modals.DropAll(a.State())
		d.Keys(":")
		if got := inFilter(a, "palette"); got != c.paletteWant {
			t.Errorf("%s: palette starts in filter = %v, want %v", c.mode, got, c.paletteWant)
		}
	}

	a, d := demoLegacy(t)
	setSettingForTest(t, a, SetPickerDefaultMode, PickerDefaultModeAllNormal)
	setSettingForTest(t, a, SetPickerStart, []any{map[string]any{"match": "nouns", "start": "filter"}})
	d.Keys("g", "n")
	if a.Mode() != ModePickerFilter {
		t.Errorf("ui.pickerStart nouns=filter under all-normal: g n mode = %q, want %q", a.Mode(), ModePickerFilter)
	}
	d.Keys("esc", "esc", "esc", ":")
	if a.Mode() != ModePicker {
		t.Errorf("ui.pickerStart naming only nouns: palette mode = %q, want %q (all-normal)", a.Mode(), ModePicker)
	}
}

// ui.pickerWrap, one case per value: ctrl+p on a picker just opened (the
// nouns picker, in normal mode) and on the palette (in its filter line)
// focuses the last row with wrap on and stays on the first with it off;
// ctrl+n from the last row goes back to the first only with wrap on.
func TestPickerWrapSetting(t *testing.T) {
	for _, wrap := range []bool{true, false} {
		a, d := demoLegacy(t)
		setSettingForTest(t, a, SetPickerWrap, wrap)
		d.Keys("g", "n")
		pm := a.activePicker("nouns").Model()
		last := len(pm.Filtered()) - 1
		d.Keys("ctrl+p")
		want := 0
		if wrap {
			want = last
		}
		if pm.SelectedIdx != want {
			t.Fatalf("wrap=%v: ctrl+p on the opened nouns picker focused row %d, want %d", wrap, pm.SelectedIdx, want)
		}
		d.Keys("G", "ctrl+n")
		want = last
		if wrap {
			want = 0
		}
		if pm.SelectedIdx != want {
			t.Fatalf("wrap=%v: ctrl+n on the last row focused row %d, want %d", wrap, pm.SelectedIdx, want)
		}
		d.Keys("esc", "esc", ":")
		list := a.activePalette().Model().Picker
		d.Keys("ctrl+p")
		want = 0
		if wrap {
			want = len(list.Filtered()) - 1
		}
		if list.SelectedIdx != want {
			t.Fatalf("wrap=%v: ctrl+p on the opened palette focused row %d, want %d", wrap, list.SelectedIdx, want)
		}
	}
}
