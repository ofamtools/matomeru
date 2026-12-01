package harness_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"ofam.dev/matomeru/harness"
)

// Each writer changes one thing in harnesses.json, and every save keeps a
// dated backup of the file it replaces.
func TestWritersAndBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "harnesses.json")
	if err := os.WriteFile(path, []byte(`{"harnesses":{"mine":{"command":["mine"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := harness.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := harness.Edit(&cfg, "claude", "command", `["claude","--x"]`); err != nil {
		t.Fatal(err)
	}
	if err := harness.Edit(&cfg, "claude", "nosuchfield", "1"); err == nil {
		t.Fatal("an unknown field is an error, not a silent drop")
	}
	if err := harness.SetDefault(&cfg, "codex"); err != nil {
		t.Fatal(err)
	}
	if err := harness.SetDisabled(&cfg, "pi", true); err != nil {
		t.Fatal(err)
	}
	copyID, err := harness.Duplicate(&cfg, "claude", "")
	if err != nil || copyID != "claude-copy" {
		t.Fatalf("duplicate = %q, %v", copyID, err)
	}
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	backup, err := harness.SaveWithBackup(path, cfg, now)
	if err != nil || backup != harness.BackupPath(path, now) {
		t.Fatalf("backup = %q, %v", backup, err)
	}
	if old, _ := os.ReadFile(backup); string(old) != `{"harnesses":{"mine":{"command":["mine"]}}}` {
		t.Fatalf("backup holds %q", old)
	}

	reloaded, err := harness.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	listed := harness.List(nil, reloaded, path)
	get := func(id string) harness.Listed {
		i := slices.IndexFunc(listed, func(l harness.Listed) bool { return l.ID == id })
		if i < 0 {
			t.Fatalf("%s not listed", id)
		}
		return listed[i]
	}
	if c := get("claude"); !slices.Equal(c.Command, []string{"claude", "--x"}) || c.Origin != harness.OriginOverride {
		t.Fatalf("claude = %+v", c)
	}
	if !get("codex").Default || !get("pi").Disabled || get("mine").Origin != harness.OriginUser {
		t.Fatal("default, disabled or origin not written")
	}
	if cp := get("claude-copy"); !slices.Equal(cp.Command, []string{"claude", "--x"}) || cp.HookConfig == nil {
		t.Fatalf("copy lacks the resolved fields: %+v", cp)
	}
	if err := harness.SetDisabled(&reloaded, "pi", false); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.SaveWithBackup(path, reloaded, now); err != nil {
		t.Fatal(err)
	}
	if old, _ := os.ReadFile(backup); string(old) != `{"harnesses":{"mine":{"command":["mine"]}}}` {
		t.Fatal("the first backup of the day is kept")
	}
}
