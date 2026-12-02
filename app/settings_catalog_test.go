package app

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"ofam.dev/matomeru/defaults"
	"ofam.dev/matomeru/defaults/settings"
	"ofam.dev/ochazuke/core"
)

func TestSettingsCatalogParity(t *testing.T) {
	if _, err := settings.Load(); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile("testdata/settings_specs.json")
	if err != nil {
		t.Fatal(err)
	}
	var want []core.ParamSpec
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	if err := defaults.NormalizeParams(want); err != nil {
		t.Fatal(err)
	}

	got := SettingSpecs()
	if len(got) != len(want) {
		t.Fatalf("got %d Settings form fields, want %d", len(got), len(want))
	}
	for i, p := range got {
		if !reflect.DeepEqual(p, want[i]) {
			t.Errorf("Settings field %d = %+v, want %+v", i, p, want[i])
		}
	}

	values := DefaultSettings()
	for _, p := range want {
		if v, ok := values[p.Name]; !ok || !reflect.DeepEqual(v, p.Default) {
			t.Errorf("default for %s = %v (%T), want %v (%T)", p.Name, v, v, p.Default, p.Default)
		}
		delete(values, p.Name)
	}
	legacy, err := defaults.ReadJSON[[]core.ParamSpec](os.DirFS("testdata"), "settings_config_defaults.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := defaults.NormalizeParams(legacy); err != nil {
		t.Fatal(err)
	}
	if len(values) != len(legacy) {
		t.Fatalf("got %d settings outside the form, want %d", len(values), len(legacy))
	}
	for _, p := range legacy {
		if v, ok := values[p.Name]; !ok || !reflect.DeepEqual(v, p.Default) {
			t.Errorf("default for %s = %v (%T), want %v (%T)", p.Name, v, v, p.Default, p.Default)
		}
	}
}
