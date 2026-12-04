package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The harness CLI verbs: edit writes harnesses.json with a dated backup,
// show prints the edited entry, test-launch prints its argv.
func TestHarnessCLIShowEditTestLaunch(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("MTM_CONFIG_DIR", cfg)
	t.Setenv("PATH", t.TempDir()) // no o-ai: installed comes from nothing
	path := filepath.Join(cfg, "harnesses.json")
	if err := os.WriteFile(path, []byte(`{"harnesses":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	out, errOut, code := runCLI(t, "harness", "edit", "claude", "command", `["claude","--x"]`)
	if code != 0 || !strings.Contains(out, "backup: "+path+".bak-") {
		t.Fatalf("edit: code=%d out=%q err=%q", code, out, errOut)
	}
	out, errOut, code = runCLI(t, "harness", "show", "claude", "--json")
	var shown struct {
		Command []string `json:"command"`
		Origin  string   `json:"origin"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &shown) != nil || strings.Join(shown.Command, " ") != "claude --x" || shown.Origin != "override" {
		t.Fatalf("show: code=%d out=%q err=%q", code, out, errOut)
	}
	out, errOut, code = runCLI(t, "harness", "test-launch", "claude", "--prompt", "hello")
	if code != 0 || !strings.HasPrefix(out, "claude --x hello") {
		t.Fatalf("test-launch: code=%d out=%q err=%q", code, out, errOut)
	}
}
