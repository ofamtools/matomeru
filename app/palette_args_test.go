package app

import (
	"context"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/modal"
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

// TestRefPickerFromHereAndEveryNoun: the ref picker puts the record that
// was focused when `:` opened in its first row, badged "from here", honours
// SourceQuery, and lists an extension noun's cached records.
func TestRefPickerFromHereAndEveryNoun(t *testing.T) {
	a, d := paletteArgsTestApp(t)
	d.Keys("2", "j", "j")
	focused, ok := a.subject(a.State(), core.Command{})
	if !ok || focused.Kind != data.KindTask {
		t.Fatalf("no focused task on the Tasks page: %v", focused)
	}
	d.Keys(":")
	d.Type("palette.args.test.cmd")
	d.Keys("tab", "enter")
	pm := a.modals.Top().(*modal.PickerModal).Model()
	first := pm.Items[0]
	if first.Ref == nil || *first.Ref != focused || first.Badges[0] != fromHereBadge {
		t.Fatalf("first row = %+v, want the focused %v badged from here", first, focused)
	}
	for _, it := range pm.Items[1:] {
		if it.Ref != nil && *it.Ref == focused {
			t.Fatalf("focused record listed twice")
		}
	}

	a.cfg.userSettings[SetRefPickerFromHere] = false
	a.reloadSettings()
	if here := a.fromHereRefs(nil); len(here) != 0 {
		t.Fatalf("fromHere off: still offers %v", here)
	}
	a.cfg.userSettings[SetRefPickerFromHere] = true
	a.reloadSettings()
	for !a.modals.Empty() {
		a.popModal(a.State(), modal.CloseCancel)
	}
	if here := a.fromHereRefs(nil); len(here) != 0 {
		t.Fatalf("with every overlay closed the left-over origin still offers %v", here)
	}

	if _, recs := a.queryRefPickerRecords([]string{data.KindTask}, `id == "`+focused.ID+`"`); len(recs) != 1 || recs[0].Ref() != focused {
		t.Fatalf("sourceQuery kept %d records, want only %v", len(recs), focused)
	}

	a.RegisterRecordSource("o-widget", RecordSourceFuncs{
		List: func(context.Context, string) ([]data.Record, error) { return nil, nil },
		Rev:  func(string) int64 { return 1 },
	})
	a.bindKindSource("w.item", "o-widget")
	a.ext.readCache.Put("w.item", []data.Record{{Kind: "w.item", ID: "w1", Fields: map[string]any{"name": "alpha"}}}, 1)
	if a.ext.sourceRevs == nil {
		a.ext.sourceRevs = map[string]int64{}
	}
	a.ext.sourceRevs["w.item"] = 1
	if _, recs := a.queryRefPickerRecords([]string{"w.item"}, ""); len(recs) != 1 || recs[0].ID != "w1" {
		t.Fatalf("extension noun records = %v, want [w1]", recs)
	}
}
