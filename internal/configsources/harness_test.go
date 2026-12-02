package configsources

import (
	"os"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/harness"
)

// The harness writer edits one field of a harnesses.json entry (keeping a
// dated backup of the file it replaces), archives through "disabled", and an
// entry left with nothing of its own is removed.
func TestHarnessWriterEditsFileWithBackup(t *testing.T) {
	dir := t.TempDir()
	day := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	w := Harness{Path: HarnessPath(dir), Now: func() time.Time { return day }}
	if err := os.WriteFile(w.Path, []byte("{\"harnesses\": {}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.Write("harness", "claude", map[string]any{"label": "Claude (mine)"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := w.Write("harness", "claude", map[string]any{w.ArchiveField("harness"): true}, nil); err != nil {
		t.Fatal(err)
	}
	cfg, err := harness.LoadFile(w.Path)
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := harness.UserEntry(cfg, "claude"); e.Label != "Claude (mine)" || !e.Disabled {
		t.Fatalf("entry = %+v", e)
	}
	_, owned, ok, err := w.Current("harness", "claude")
	if err != nil || !ok || owned["label"] != "Claude (mine)" || owned["disabled"] != true {
		t.Fatalf("Current owned = %v, %v, %v", owned, ok, err)
	}
	backup, err := os.ReadFile(harness.BackupPath(w.Path, day))
	if err != nil || !strings.Contains(string(backup), "\"harnesses\": {}") {
		t.Fatalf("backup = %q, %v (want the file before the first write of the day)", backup, err)
	}
	if err := w.Write("harness", "claude", nil, []string{"label", "disabled"}); err != nil {
		t.Fatal(err)
	}
	cfg, _ = harness.LoadFile(w.Path)
	if _, ok := harness.UserEntry(cfg, "claude"); ok {
		t.Fatal("an entry with no fields of its own stayed in harnesses.json")
	}
}
