package app

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
)

func TestCommandSpecsChoiceSources(t *testing.T) {
	_, err := bundledCommands()
	if err != nil {
		t.Fatal(err)
	}

	reg := make(core.Registry)
	reg.Register(CommandSpecs()...)
	check := func(id, name string, want []string) {
		t.Helper()
		spec, ok := reg.Lookup(id)
		if !ok {
			t.Fatalf("missing verb %q", id)
		}
		for _, p := range spec.Params {
			if p.Name == name {
				if !slices.Equal(p.Enum, want) {
					t.Errorf("%s %s choices = %v, want %v", id, name, p.Enum, want)
				}
				return
			}
		}
		t.Errorf("missing %s parameter %s", id, name)
	}
	check(CmdStandardToggle, standardArgSetting, booleanSettingNames())
	check(CmdSchemaPropAdd, "type", config.SchemaFieldTypes())
	check(CmdInsertPickerOpen, "source", insertSourceIDs())
	check(CmdWorkViewSet, "view", workViewIDs(true))
	check(views.CmdNew, "kind", nil) // The palette supplies the live noun kinds.
}
