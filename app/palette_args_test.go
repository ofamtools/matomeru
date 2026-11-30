package app

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func paletteArgsTestApp(t *testing.T) (*App, *Driver) {
	t.Helper()
	a, d := demoLegacy(t)
	a.bind.specs = append(a.bind.specs, core.CommandSpec{
		ID:          "palette.args.test.cmd",
		Description: "Command with a ref param",
		Params:      []core.ParamSpec{{Name: "target", Type: core.ParamRef, RefKinds: []string{data.KindTask}}},
	})
	return a, d
}

// TestPaletteEnterOnArgumentPicks: enter on an argument field of `:` opens
// that field's picker and keeps the palette open; enter on the Run row runs,
// and enter on the command list still runs as before.
func TestPaletteEnterOnArgumentPicks(t *testing.T) {
	a, d := paletteArgsTestApp(t)
	d.Keys(":")
	d.Type("palette.args.test.cmd")
	d.Keys("tab", "enter")
	if !slices.Equal(a.modals.IDs(), []string{"palette", "ref"}) {
		t.Fatalf("enter on a ref field: want [palette ref], got %v", a.modals.IDs())
	}
	d.Keys("enter")
	if !slices.Equal(a.modals.IDs(), []string{"palette"}) || a.Mode() != ModeForm {
		t.Fatalf("after the pick: want [palette] in form mode, got %v %q", a.modals.IDs(), a.Mode())
	}
	d.Keys("j")
	if f := a.activePalette().Model().ActiveForm; !f.OnSubmitRow() {
		t.Fatalf("j did not reach Run: idx=%d", f.ActiveIdx)
	}
	d.Keys("enter")
	if len(a.modals.IDs()) != 0 {
		t.Fatalf("enter on Run should run and close the palette, got %v", a.modals.IDs())
	}

	d.Keys(":")
	d.Type("palette.args.test.cmd")
	d.Keys("enter")
	if len(a.modals.IDs()) != 0 {
		t.Fatalf("enter on the command list should still run, got %v", a.modals.IDs())
	}
}

// TestPaletteRunRowOff: with ui.palette.runRow off the form has no Run row
// and ctrl+s still runs.
func TestPaletteRunRowOff(t *testing.T) {
	a, d := paletteArgsTestApp(t)
	a.cfg.userSettings[SetPaletteRunRow] = false
	a.reloadSettings()
	d.Keys(":")
	d.Type("palette.args.test.cmd")
	d.Keys("tab", "j")
	if f := a.activePalette().Model().ActiveForm; f.SubmitRow || f.OnSubmitRow() {
		t.Fatalf("runRow off: form shows a Run row")
	}
	d.Keys("ctrl+s")
	if len(a.modals.IDs()) != 0 {
		t.Fatalf("ctrl+s should run and close the palette, got %v", a.modals.IDs())
	}
}
