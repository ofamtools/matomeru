package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"ofam.dev/matomeru/harness"
	"ofam.dev/matomeru/mcpui"
)

const (
	// EnvHandoffSummarizerCmd names a shell command that replaces the
	// harness's headless command: it reads the handoff prompt on stdin and
	// prints the new handoff document on stdout.
	EnvHandoffSummarizerCmd = "MTM_HANDOFF_SUMMARIZER_CMD"

	handoffCmdWaitDelay  = 2 * time.Second
	handoffMaxOutputSize = 256 * 1024
)

// handoffScrubbedEnv are the variables that tie a process to a pane. The
// summarizer is not a pane: with them set, its own hook events would be
// recorded as the turns of whichever pane the daemon was started from.
var handoffScrubbedEnv = []string{mcpui.EnvPaneID, mcpui.EnvTaskID, EnvMCPURL, "TUIOS_PANE_ID"}

// HarnessHandoffRunner writes pane handoff documents by running the headless
// command of the configured harness (harnesses.json) once per refresh.
type HarnessHandoffRunner struct {
	// ConfigDir holds harnesses.json; empty uses the built-in harnesses.
	ConfigDir string
	// Getenv reads the environment; nil uses os.Getenv.
	Getenv func(string) string
}

// NewHarnessHandoffRunner returns the runner over configDir's harnesses.json.
func NewHarnessHandoffRunner(configDir string) *HarnessHandoffRunner {
	return &HarnessHandoffRunner{ConfigDir: configDir}
}

// Summarize implements mcpui.HandoffRunner.
func (r *HarnessHandoffRunner) Summarize(ctx context.Context, req mcpui.HandoffRequest) (string, error) {
	argv, env, err := r.command(req.Harness)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin = strings.NewReader(req.Prompt)
	// Outside any project: the summarizer must not load a repository's agent
	// instructions or leave session files in it.
	cmd.Dir = os.TempDir()
	cmd.Env = handoffEnv(os.Environ(), env)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	cmd.WaitDelay = handoffCmdWaitDelay
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errOut.String())
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return "", fmt.Errorf("%s: %w %s", argv[0], err, msg)
	}
	raw := out.Bytes()
	if len(raw) > handoffMaxOutputSize {
		raw = raw[:handoffMaxOutputSize]
	}
	return strings.ToValidUTF8(string(raw), ""), nil
}

// command resolves the argv and extra environment of one summarizer run.
func (r *HarnessHandoffRunner) command(harnessID string) ([]string, map[string]string, error) {
	getenv := r.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	if sh := strings.TrimSpace(getenv(EnvHandoffSummarizerCmd)); sh != "" {
		return []string{"sh", "-c", sh}, nil, nil
	}
	var cfg harness.FileConfig
	if r.ConfigDir != "" {
		if loaded, err := harness.LoadFile(filepath.Join(r.ConfigDir, "harnesses.json")); err == nil {
			cfg = loaded
		}
	}
	entry, ok := harness.ResolveEntry(harnessID, cfg)
	if !ok {
		return nil, nil, fmt.Errorf("harness %q is not in harnesses.json", harnessID)
	}
	argv, env, ok := harness.HeadlessCommand(entry)
	if !ok {
		return nil, nil, fmt.Errorf("harness %q has no headless command: add \"headless\" to it in harnesses.json", harnessID)
	}
	if len(argv) == 0 {
		return nil, nil, errors.New("empty headless command")
	}
	return argv, env, nil
}

// handoffEnv is base without the pane-identifying variables, plus extra.
func handoffEnv(base []string, extra map[string]string) []string {
	out := make([]string, 0, len(base)+len(extra))
next:
	for _, kv := range base {
		for _, name := range handoffScrubbedEnv {
			if strings.HasPrefix(kv, name+"=") {
				continue next
			}
		}
		out = append(out, kv)
	}
	for k, v := range extra {
		out = append(out, k+"="+v)
	}
	return out
}

// NotePaneBudgetWarn tells the handoff summarizer that paneID crossed its
// context budget warning, so its handoff document is refreshed in the
// background (setting agent.handoffOnBudgetWarn). The budget evaluation calls
// it on the ok -> warn edge. It never blocks.
func (s *Server) NotePaneBudgetWarn(paneID string) bool {
	return s.handoffs.NoteBudgetWarn(paneID)
}

// newPaneHandoffs builds the daemon's handoff manager: settings from
// cfg.ConfigDir, files in the store's managed files directory.
func newPaneHandoffs(cfg Config, clock func() time.Time) *mcpui.HandoffManager {
	m := mcpui.NewHandoffManager(cfg.Store)
	m.Runner = cfg.PaneHandoffRunner
	m.ConfigDir = cfg.ConfigDir
	m.Clock = clock
	return m
}
