package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ofam.dev/matomeru/app"
	cfg "ofam.dev/matomeru/internal/config"
)

func TestConfigAccessCLIAndMCP(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "owner config")
	t.Setenv("MTM_CONFIG_DIR", dir)
	c := cli{t: t, db: ":memory:"}
	all := decode[map[string]json.RawMessage](t, c.json("config", "defaults", "--json"))
	for _, kind := range []string{"bindings", "modes", "settings", "nouns", "presentations", "routes", "pages", "verbs", "harnesses", "themes", "handlers", "actions"} {
		if _, ok := all[kind]; !ok {
			t.Errorf("missing kind %s", kind)
		}
	}
	direct := decode[any](t, c.json("config", "defaults", "--kind", "settings"))
	remote := decode[any](t, c.ok("mcp", "call", "config.defaults", `{"kind":"settings"}`))
	if !reflect.DeepEqual(direct, remote) {
		t.Fatal("CLI and MCP defaults differ")
	}
	sources := decode[[]cfg.ConfigSource](t, c.json("config", "sources", "--json"))
	remoteSources := decode[[]cfg.ConfigSource](t, c.ok("mcp", "call", "config.sources", `{}`))
	if !reflect.DeepEqual(sources, remoteSources) {
		t.Fatal("CLI and MCP sources differ")
	}
	path := strings.TrimSpace(c.ok("config", "edit", "bindings", "--path"))
	if path != filepath.Join(dir, "bindings.json") {
		t.Fatalf("path=%q", path)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("--path wrote files: %v", err)
	}
	output := filepath.Join(t.TempDir(), "defaults")
	manifest := decode[cfg.ConfigManifest](t, c.json("config", "defaults", "--kind", "bindings", "--dir", output))
	if len(manifest.Files) < 2 {
		t.Fatalf("aggregate and packaged files absent: %+v", manifest)
	}
	c.fails("config", "defaults", "--kind", "unknown")
	c.fails("config", "edit", "settings", "extra")
	c.fails("config", "sources", "unexpected")
	// Run a deterministic fake editor with options and a path containing spaces.
	t.Setenv("EDITOR", `printf '%s\n' --`)
	opened := c.ok("config", "edit", "settings")
	if !strings.Contains(opened, filepath.Join(dir, "settings.json")) {
		t.Fatalf("editor argv: %s", opened)
	}
	original := []byte("// preserve\n{\"mouse\":false}\n")
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), original, 0o600); err != nil {
		t.Fatal(err)
	}
	c.ok("config", "edit", "settings")
	got, _ := os.ReadFile(filepath.Join(dir, "settings.json"))
	if string(got) != string(original) {
		t.Fatal("edit overwrote existing content")
	}
	access, err := app.NewConfigAccess()
	if err != nil {
		t.Fatal(err)
	}
	defaults, err := access.Defaults("settings")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(defaults)
	if !json.Valid(raw) {
		t.Fatal("invalid service defaults")
	}
}
