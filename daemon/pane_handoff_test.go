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
// inherits the headless arguments of the built-in running the same program,
// and the summarizer, which reads an untrusted transcript, never keeps a flag
// that lifts permission checks or the sandbox.
func TestHarnessHandoffRunnerResolvesSafeHeadlessCommand(t *testing.T) {
	dir := t.TempDir()
	cfg := harness.FileConfig{Harnesses: map[string]harness.HarnessConfig{
		"claude-fable": {Name: "claude-fable", Command: []string{"claude", "--model", "fable", "--dangerously-skip-permissions", "--permission-mode", "bypassPermissions"}},
		"codex-sol":    {Name: "codex-sol", Command: []string{"codex", "exec", "-m", "gpt-6.2-sol", "--dangerously-bypass-approvals-and-sandbox", "--dangerously-bypass-hook-trust", "--skip-git-repo-check"}},
		"my-agent":     {Name: "my-agent", Command: []string{"my-agent"}},
	}}
	if err := harness.SaveFile(filepath.Join(dir, "harnesses.json"), cfg); err != nil {
		t.Fatal(err)
	}
	r := &HarnessHandoffRunner{ConfigDir: dir, Getenv: func(string) string { return "" }}
	want := map[string][]string{
		"claude-fable": {"claude", "--model", "fable", "-p", "--tools", "", "--strict-mcp-config", "--no-session-persistence"},
		"codex-sol":    {"codex", "-m", "gpt-6.2-sol", "exec", "--sandbox", "read-only", "--skip-git-repo-check", "-"},
	}
	for id, wantArgv := range want {
		argv, _, err := r.command(id)
		if err != nil || !slices.Equal(argv, wantArgv) {
			t.Errorf("%s headless argv = %q, %v; want %q", id, argv, err, wantArgv)
		}
		for _, arg := range argv {
			if strings.Contains(arg, "dangerously") || arg == "bypassPermissions" {
				t.Errorf("%s summarizer argv keeps %q: %q", id, arg, argv)
			}
		}
	}
	if _, _, err := r.command("my-agent"); err == nil || !strings.Contains(err.Error(), "headless") {
		t.Fatalf("a harness without a headless command resolved: %v", err)
	}
}
