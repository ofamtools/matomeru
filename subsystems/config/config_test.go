package config_test

import (
	"slices"
	"testing"

	"ofam.dev/matomeru/subsystems/config"
)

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
