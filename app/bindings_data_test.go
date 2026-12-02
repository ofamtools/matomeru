package app

import (
	"encoding/json"
	"io/fs"
	"path"
	"testing"

	"ofam.dev/ochazuke/config"
)

// Every embedded binding file loads, every file in app/bindings/ is listed in
// manifest.json (no silent orphans), and all rows are valid against the app's
// modes and command catalog, as a user's bindings.json must be.
func TestDataBindingsLoad(t *testing.T) {
	rows, err := loadDataBindings(bindingFiles)
	if err != nil || len(rows) == 0 {
		t.Fatalf("app/bindings/*.json: %d rows, err %v", len(rows), err)
	}
	raw, err := fs.ReadFile(bindingFiles, bindingManifest)
	if err != nil {
		t.Fatalf("read %s: %v", bindingManifest, err)
	}
	var steps []bindingStep
	if err := json.Unmarshal(config.StripJSONC(raw), &steps); err != nil {
		t.Fatalf("parse %s: %v", bindingManifest, err)
	}
	listed := map[string]bool{}
	for _, st := range steps {
		if st.File != "" {
			listed[path.Join("bindings", st.File)] = true
		}
	}
	files, err := fs.Glob(bindingFiles, "bindings/*.json")
	if err != nil {
		t.Fatalf("glob bindings: %v", err)
	}
	for _, f := range files {
		if f == bindingManifest {
			continue
		}
		if !listed[f] {
			t.Errorf("%s is embedded in app/bindings/ but missing from %s", f, bindingManifest)
		}
	}
	a, _ := demo(t)
	for _, d := range config.CheckBindings(Modes(), rows, a.bind.specs...) {
		if d.Severity == config.SevError {
			t.Errorf("app/bindings row %d: %s", d.Index, d.Message)
		}
	}
}
