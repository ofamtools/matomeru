package app

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/configsources"
	"ofam.dev/ochazuke/core"
)

// An edit of a setting or binding record in a running app writes the
// override file and is live at the next wake-up: the settings and the
// keymap are loaded again.
func TestDefinitionEditIsLive(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	a, err := New(store, Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"setting", kindBinding} { // what a page showing them reads
		a.externalRecords(kind)
	}
	a.WaitBackground()
	a.wakeUp(a.State(), core.Command{ID: CmdWake})
	row := DefaultBindings()[0]
	id := configsources.BindingID(data.ProvenanceBuiltin, row)
	for _, p := range []data.PatchInput{
		{Ref: core.Ref{Kind: "setting", ID: SetToast}, Fields: map[string]any{"value": false}},
		{Ref: core.Ref{Kind: kindBinding, ID: id}, Fields: map[string]any{"hint": "renamed"}},
	} {
		if _, _, err := a.Store.Patch(p, User); err != nil {
			t.Fatalf("patch %v: %v", p.Ref, err)
		}
	}
	a.wakeUp(a.State(), core.Command{ID: CmdWake})
	if a.cfg.Settings.Bool(SetToast, true) {
		t.Fatal("ui.toast still on after the record edit")
	}
	if !slices.ContainsFunc(a.bind.bindings, func(b core.Binding) bool { return b.Command == row.Command && b.Hint == "renamed" }) {
		t.Fatal("the keymap has no row with the new hint")
	}
}
