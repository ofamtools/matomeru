package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// servedCLI points the CLI at a temp store and config directory.
func servedCLI(t *testing.T) {
	t.Helper()
	t.Setenv("MTM_CONFIG_DIR", t.TempDir())
	t.Setenv("MTM_DB", filepath.Join(t.TempDir(), "mtm.db"))
}

func cliRecords(t *testing.T, args ...string) []map[string]any {
	t.Helper()
	out, stderr, code := runCLI(t, args...)
	if code != 0 {
		t.Fatalf("mtm %v: %s", args, stderr)
	}
	var recs []map[string]any
	if err := json.Unmarshal([]byte(out), &recs); err != nil {
		t.Fatalf("mtm %v: %v\n%s", args, err, out)
	}
	return recs
}

// A registry's definitions (the verbs) list through the generic noun CLI,
// and starring one keeps a shadow the next list shows.
func TestServedDefinitionsCLI(t *testing.T) {
	servedCLI(t)
	verbs := cliRecords(t, "verb", "list", "--format", "json")
	if len(verbs) < 100 {
		t.Fatalf("mtm verb list: %d verbs", len(verbs))
	}
	id, _ := verbs[0]["id"].(string)
	if _, stderr, code := runCLI(t, "verb", "star", id); code != 0 {
		t.Fatalf("mtm verb star %s: %s", id, stderr)
	}
	if starred := cliRecords(t, "verb", "list", "--starred", "--format", "json"); len(starred) != 1 || starred[0]["id"] != id {
		t.Fatalf("mtm verb list --starred = %v", starred)
	}
}

// A config-file collection's command keeps the generic noun verbs it does
// not define: `mtm agent.profile get` reads a built-in profile.
func TestServedConfigFileCLI(t *testing.T) {
	servedCLI(t)
	out, stderr, code := runCLI(t, "agent.profile", "get", "opus-implementer", "--format", "json")
	if code != 0 {
		t.Fatalf("mtm agent.profile get: %s", stderr)
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(out), &rec); err != nil || rec["id"] != "opus-implementer" {
		t.Fatalf("mtm agent.profile get = %s (%v)", out, err)
	}
}

// The concept nouns list through the generic noun CLI with no records
// created: scopes, traits and components always; registers and nodes are
// empty where no TUI runs (nodes read the tree a TUI exported).
func TestServedConceptNounsCLI(t *testing.T) {
	servedCLI(t)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	for _, noun := range []string{"scope", "trait", "component"} {
		if recs := cliRecords(t, noun, "list", "--format", "json"); len(recs) == 0 {
			t.Errorf("mtm %s list: no records", noun)
		}
	}
	for _, noun := range []string{"register", "node"} {
		cliRecords(t, noun, "list", "--format", "json")
	}
}
