package aitools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"ofam.dev/matomeru/ext/exec"
)

// spawnPane starts the argv in a Matomeru pane and submits prompt through Matomeru.
func spawnPane(mtm, title, harness, cwd, prompt string, argv []string) (string, error) {
	args := []string{"pane", "spawn", "--json", "--title", title, "--harness", harness, "--cmd", shellCommand(argv)}
	if cwd != "" {
		args = append(args, "--cwd", cwd)
	}
	if prompt != "" {
		args = append(args, "--prompt", prompt)
	}
	for _, anchor := range [][2]string{{"--task", "MTM_TASK_ID"}, {"--project", "MTM_PROJECT_ID"}} {
		if id := os.Getenv(anchor[1]); id != "" {
			args = append(args, anchor[0], id)
		}
	}
	raw, err := runProcess(append([]string{mtm}, args...))
	if err != nil {
		return "", err
	}
	var reply struct {
		Pane struct {
			ID string `json:"id"`
		} `json:"pane"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return "", fmt.Errorf("read spawned pane: %w", err)
	}
	if reply.Pane.ID == "" {
		return "", fmt.Errorf("Matomeru did not return a pane ID")
	}
	return reply.Pane.ID, nil
}

func runProcess(argv []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return exec.RunContext(ctx, argv)
}

// The pane API takes a shell command. Quote each argument as a literal.
func shellCommand(argv []string) string {
	parts := make([]string, len(argv))
	for n, arg := range argv {
		parts[n] = "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
	}
	return strings.Join(parts, " ")
}
