package app

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	settingsdefaults "ofam.dev/matomeru/defaults/settings"
	"ofam.dev/matomeru/ext"
	"ofam.dev/matomeru/harness"
	cfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/config"
)

func TestConfigAccessDefaultsAndMaterialization(t *testing.T) {
	access, err := NewConfigAccess()
	if err != nil {
		t.Fatal(err)
	}
	got, err := access.Defaults("bindings")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got)
	rows, err := config.LoadBindings(raw)
	originalBindings, _ := json.Marshal(DefaultBindings())
	roundTrip, _ := json.Marshal(rows)
	if err != nil || !bytes.Equal(originalBindings, roundTrip) {
		t.Fatalf("bindings round trip: %v (%d rows)", err, len(rows))
	}
	dir := t.TempDir()
	manifest, err := access.Materialize("all", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Files) < 30 {
		t.Fatalf("incomplete manifest: %v", manifest)
	}
	for _, name := range manifest.Files {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !json.Valid(raw) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// Original asset payloads survive pretty printing without lost fields.
	err = fs.WalkDir(bindingFiles, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		original, err := fs.ReadFile(bindingFiles, name)
		if err != nil {
			return err
		}
		written, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		var before, after any
		json.Unmarshal(original, &before)
		json.Unmarshal(written, &after)
		if !reflect.DeepEqual(before, after) {
			t.Errorf("changed packaged data: %s", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"harnesses.json", "theme_tokens.json", "pane_style_rules.json", "budget_defaults.json", "universal_fields.json", "catalogs/harness.json", "config_domains.json"} {
		if !slices.Contains(manifest.Files, name) {
			t.Errorf("missing %s", name)
		}
	}
	if _, err := access.Defaults("not-a-kind"); err == nil {
		t.Fatal("unknown kind accepted")
	}
	settingsDir := t.TempDir()
	settingsManifest, err := access.Materialize("settings", settingsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"general.json", "catalog/form.json"} {
		exportPath := "settings/" + name
		if !slices.Contains(settingsManifest.Files, exportPath) {
			t.Errorf("settings export is missing %s", exportPath)
			continue
		}
		original, err := fs.ReadFile(settingsdefaults.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		written, err := os.ReadFile(filepath.Join(settingsDir, exportPath))
		if err != nil {
			t.Fatal(err)
		}
		var before, after any
		if err := json.Unmarshal(original, &before); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(written, &after); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, after) {
			t.Errorf("changed packaged data: %s", exportPath)
		}
	}
}

func TestConfigAccessSourcesAndOverrideSkeletons(t *testing.T) {
	access, err := NewConfigAccess()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, kind := range []string{"bindings", "settings", "themes", "harnesses", "handlers", "actions", "schemas", "presentations", "routes", "agent_profiles", "prompt_segments", "context_rules"} {
		path, err := access.EnsureOverride(dir, kind)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil || !json.Valid(raw) {
			t.Fatalf("%s: %s (%v)", kind, raw, err)
		}
	}
	if _, err := harness.LoadFile(filepath.Join(dir, "harnesses.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.LoadSchemas(dir); err != nil {
		t.Fatal(err)
	}
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	a, err := New(store, Options{ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if len(a.Warnings) > 0 {
		t.Fatalf("minimal override warnings: %v", a.Warnings)
	}
	original := []byte("// keep the owner's content\n{\"mouse\":false}\n")
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := access.EnsureOverride(dir, "settings"); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(original, after) {
		t.Fatal("existing override overwritten")
	}
	if err := os.MkdirAll(filepath.Join(dir, "bindings"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bindings", "one.jsonc"), []byte(`[{"mode":"normal","keys":["x"],"command":"motion.up"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	sources := access.Sources(dir)
	for _, s := range sources {
		if s.Error != "" {
			t.Errorf("%s: %s", s.Kind, s.Error)
		}
		switch s.Kind {
		case "bindings":
			if s.DefaultCount != len(DefaultBindings()) || s.OverrideCount != 1 || !s.UserExists {
				t.Errorf("bindings source: %+v", s)
			}
		case "settings":
			if s.OverrideCount != 1 {
				t.Errorf("settings source: %+v", s)
			}
		case "nouns":
			schemas, _ := data.EmbeddedSchemas()
			if s.DefaultCount != len(schemas) || s.OverrideCount != 0 {
				t.Errorf("nouns source: %+v", s)
			}
		}
	}
}

func TestConfigBindingsDropInsRuntimeAndCheck(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bindings"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, raw string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("bindings/10-first.json", `[{"mode":"normal","keys":["f12"],"command":"motion.up"}]`)
	write("bindings/20-last.jsonc", `// higher precedence
 [{"mode":"normal","keys":["f12"],"command":"motion.down"},]`)
	write("bindings/ignored.txt", `invalid`)
	check := func(want string) {
		t.Helper()
		store, err := data.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		a, err := New(store, Options{ConfigDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		defer a.Close()
		found := false
		for _, row := range a.bind.bindings {
			if row.Mode == ModeNormal && slices.Equal(row.Keys, []string{"f12"}) {
				found = true
				if row.Command != want {
					t.Fatalf("f12 = %s, want %s", row.Command, want)
				}
				break
			}
		}
		if !found {
			t.Fatal("drop-in binding not installed")
		}
		report, err := CheckBindings(dir)
		if err != nil || len(report.Errors) > 0 {
			t.Fatalf("binding check: %v %+v", err, report.Errors)
		}
	}
	check("motion.down")
	write("bindings.json", `[{"mode":"normal","keys":["f12"],"command":"motion.left"}]`)
	check("motion.left")
	write("bindings/30-invalid.json", `[{"mode":"no-such-mode","keys":["f11"],"command":"motion.up"}]`)
	report, err := CheckBindings(dir)
	if err != nil || len(report.Errors) == 0 {
		t.Fatalf("invalid drop-in not reported: %v %+v", err, report)
	}
	write("bindings/40-malformed.json", `[oops`)
	_, problems := loadBindingDropIns(dir)
	if len(problems) != 1 {
		t.Fatalf("malformed file: %v", problems)
	}
}

func TestConfigBindingsLateCatalog(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bindings"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`[{"mode":"normal","keys":["f12"],"command":"example.inspect"}]`)
	if err := os.WriteFile(filepath.Join(dir, "bindings", "extension.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	a, err := New(store, Options{ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	hasBinding := func() bool {
		for _, row := range a.bind.bindings {
			if row.Command == "example.inspect" {
				return true
			}
		}
		return false
	}
	if hasBinding() {
		t.Fatal("unknown command was active before catalog mount")
	}
	var manifest ext.Manifest
	if err := json.Unmarshal([]byte(`{"name":"example","commands":[{"id":"example.inspect","kinds":["task"],"exec":{"argv":["example","inspect","{{id}}"]}}]}`), &manifest); err != nil {
		t.Fatal(err)
	}
	a.mountCatalogVerbs("example", manifest)
	if !hasBinding() {
		t.Fatal("drop-in binding was not restored when its command became available")
	}
}
