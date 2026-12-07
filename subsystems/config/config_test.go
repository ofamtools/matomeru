package config_test

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/values"
)

func TestFocusColorSetting(t *testing.T) {
	cfg := loadConfig(t, t.TempDir())
	ref := values.Ref{Kind: "setting", ID: "focus.color"}
	record, err := cfg.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Settings().String(ref.ID, ""); got != "theme" {
		t.Errorf("default focus color = %q, want theme", got)
	}
	want := []string{"theme", "amber", "cyan", "magenta", "green", "coral", "violet"}
	got := values.Args(record.Raw()).Strings("options")
	if record.Field("options").Kind != values.FieldList || !slices.Equal(got, want) {
		t.Fatalf("focus color options = %v, want list %v", got, want)
	}
	if _, err := record.Set("value", "cyan"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Settings().String(ref.ID, ""); got != "cyan" {
		t.Errorf("reloaded focus color = %q, want cyan", got)
	}
}

func TestReloadKeepsSubscriberSnapshotAcrossKinds(t *testing.T) {
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}

	var calls []string
	log := func(name string) func(config.Change) {
		return func(change config.Change) {
			calls = append(calls, name+":"+change.Kind())
		}
	}
	registered := false
	cfg.OnReload(func(change config.Change) {
		calls = append(calls, "first:"+change.Kind())
		if !registered {
			cfg.OnReload(log("late"))
			registered = true
		}
	})
	cfg.OnReload(log("second"))

	assertReload := func(names ...string) {
		t.Helper()
		calls = nil
		if err := cfg.Reload(); err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, kind := range cfg.Kinds() {
			for _, name := range names {
				want = append(want, name+":"+kind)
			}
		}
		if !slices.Equal(calls, want) {
			t.Errorf("calls = %v, want %v", calls, want)
		}
	}
	assertReload("first", "second")
	assertReload("first", "second", "late")
}
