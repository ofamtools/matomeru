package app

import "testing"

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
