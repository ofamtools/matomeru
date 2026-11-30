package app

import (
	"testing"

	"ofam.dev/ochazuke/config"
)

// Every embedded binding file loads, and its rows are valid against the
// app's modes and command catalog, as a user's bindings.json must be.
func TestDataBindingsLoad(t *testing.T) {
	rows, err := loadDataBindings(bindingFiles)
	if err != nil || len(rows) == 0 {
		t.Fatalf("app/bindings/*.json: %d rows, err %v", len(rows), err)
	}
	a, _ := demo(t)
	for _, d := range config.CheckBindings(Modes(), rows, a.bind.specs...) {
		if d.Severity == config.SevError {
			t.Errorf("app/bindings row %d: %s", d.Index, d.Message)
		}
	}
}
