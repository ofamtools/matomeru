package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadHandoffSettings(t *testing.T) {
	dir := t.TempDir()
	if got := LoadHandoffSettings(dir); got != DefaultHandoffSettings() || !got.Auto || got.Harness != "claude-fable" {
		t.Fatalf("defaults = %+v", got)
	}
	body := `{
  // comments are allowed
  "agent.autoHandoff": false,
  "agent.handoffHarness": "codex-astra",
  "agent.handoffEveryTurns": 4,
  "agent.handoffOnBudgetWarn": false
}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	want := HandoffSettings{Auto: false, Harness: "codex-astra", EveryTurns: 4, OnBudgetWarn: false}
	if got := LoadHandoffSettings(dir); got != want {
		t.Fatalf("settings = %+v, want %+v", got, want)
	}
}
