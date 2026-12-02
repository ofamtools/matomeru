package app

import (
	"testing"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

func setAppSetting(a *App, name string, v any) {
	a.cfg.userSettings[name] = v
	a.reloadSettings()
	a.applySettings()
}

// modal.stackUnder: visible frames the lower modal with the unfocused
// border, overlap draws it unchanged, hidden leaves only the top.
func TestModalStackUnderSetting(t *testing.T) {
	a, _ := demo(t)
	for _, id := range []string{"under.a", "under.b"} {
		pm := picker.New(id, []picker.Item{{ID: "x", Title: "x"}})
		a.Shell.State = a.pushModal(a.Shell.State, a.newPickerModal(pm, modal.PickerOptions{ID: id, WidthPct: 50}))
	}
	for _, tc := range []struct {
		under      string
		n          int
		lowerFrame bool
	}{{modal.StackUnderVisible, 2, true}, {modal.StackUnderOverlap, 2, false}, {modal.StackUnderHidden, 1, false}} {
		setAppSetting(a, SetModalStackUnder, tc.under)
		ovs := a.stackOverlays(a.State())
		if len(ovs) != tc.n {
			t.Fatalf("%s: %d overlays, want %d", tc.under, len(ovs), tc.n)
		}
		framed := len(ovs) == 2 && ovs[0].Props["borderToken"] == "unfocused.border"
		if framed != tc.lowerFrame {
			t.Fatalf("%s: lower modal framed=%v, want %v", tc.under, framed, tc.lowerFrame)
		}
	}
}

// form.boolBadge draws a modal form's bool fields as badges (on) or
// checkboxes (off).
func TestFormBoolBadgeSetting(t *testing.T) {
	a, _ := demo(t)
	fm := form.New("Bools", []core.ParamSpec{{Name: "on", Type: core.ParamBool}}, nil)
	a.Shell.State = a.pushModal(a.Shell.State, modal.NewFormModal(fm, modal.FormOptions{ID: "bools"}))
	for _, tc := range []struct {
		on   bool
		want string
	}{{true, form.BoolStyleBadge}, {false, form.BoolStyleCheckbox}} {
		setAppSetting(a, SetFormBoolBadge, tc.on)
		a.stackOverlays(a.State())
		if fm.BoolStyle != tc.want {
			t.Fatalf("form.boolBadge=%v: BoolStyle %q, want %q", tc.on, fm.BoolStyle, tc.want)
		}
	}
}

// form.enumAutocomplete: enter on an enum field (the Settings form's theme)
// opens the enum picker over the form when on, and not when off.
func TestFormEnumAutocompleteSetting(t *testing.T) {
	for _, on := range []bool{true, false} {
		a, d := demo(t)
		setAppSetting(a, SetFormEnumAutocomplete, on)
		a.Shell.State = a.settingsOpen(a.State(), core.Command{}).State
		if fm, ok := a.modals.Top().(*modal.FormModal); !ok || fm.Model().ActiveFieldName() != SetTheme {
			t.Fatalf("settings form not on %s: %+v", SetTheme, a.modals.IDs())
		}
		d.Keys("enter")
		if opened := a.modals.Len() == 2; opened != on {
			t.Fatalf("form.enumAutocomplete=%v: enum picker opened=%v (modals %v)", on, opened, a.modals.IDs())
		}
	}
}
