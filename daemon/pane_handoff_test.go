package daemon

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/harness"
	"ofam.dev/matomeru/mcpui"
)

// The summarizer gets the prompt on stdin and must not look like the pane
// the daemon was started from.
func TestHarnessHandoffRunnerFeedsStdinAndScrubsPaneEnv(t *testing.T) {
	t.Setenv(mcpui.EnvPaneID, "pane-of-the-daemon")
	r := &HarnessHandoffRunner{Getenv: func(name string) string {
		if name == EnvHandoffSummarizerCmd {
			return `printf 'pane=[%s] ' "$` + mcpui.EnvPaneID + `"; cat`
		}
		return ""
	}}
	out, err := r.Summarize(context.Background(), mcpui.HandoffRequest{Harness: "claude-fable", Prompt: "the prompt"})
	if err != nil || out != "pane=[] the prompt" {
		t.Fatalf("Summarize = %q, %v", out, err)
	}
}

// A harness is run headless from harnesses.json data: a custom harness
// inherits the headless arguments of the built-in running the same program.
func TestHarnessHandoffRunnerResolvesHeadlessCommand(t *testing.T) {
	dir := t.TempDir()
	cfg := harness.FileConfig{Harnesses: map[string]harness.HarnessConfig{
		"claude-fable": {Name: "claude-fable", Command: []string{"claude", "--model", "claude-fable-5-2"}},
		"my-agent":     {Name: "my-agent", Command: []string{"my-agent"}},
	}}
	if err := harness.SaveFile(filepath.Join(dir, "harnesses.json"), cfg); err != nil {
		t.Fatal(err)
	}
	r := &HarnessHandoffRunner{ConfigDir: dir, Getenv: func(string) string { return "" }}
	argv, _, err := r.command("claude-fable")
	if err != nil || !slices.Equal(argv, []string{"claude", "--model", "claude-fable-5-2", "-p"}) {
		t.Fatalf("claude-fable headless argv = %v, %v", argv, err)
	}
	if _, _, err := r.command("my-agent"); err == nil || !strings.Contains(err.Error(), "headless") {
		t.Fatalf("a harness without a headless command resolved: %v", err)
	}
}
