// Package aitoolhost connects AI tool launches and artifact openers to the local process host.
package aitoolhost

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func Available(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}

// Find prefers a configured bin directory to the process PATH.
func Find(binDir, name string) string {
	if bin := filepath.Join(binDir, name); Available(bin) {
		return bin
	}
	if bin, err := exec.LookPath(name); err == nil {
		return bin
	}
	return ""
}

// Spawn starts the argv in a Matomeru pane and submits prompt through Matomeru.
func Spawn(mtm, title, harness, cwd, prompt string, argv []string) (string, error) {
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
	raw, err := run(mtm, args)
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

func Open(mtm string, argv []string, terminal bool) error {
	if terminal {
		_, err := Spawn(mtm, filepath.Base(argv[0]), "zsh", "", "", argv)
		return err
	}
	_, err := run(argv[0], argv[1:])
	return err
}

func run(bin string, argv []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, argv...).Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if exit, ok := err.(*exec.ExitError); ok && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("%s: %w: %s", filepath.Base(bin), err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, err
	}
	return out, nil
}

// The pane API takes a shell command. Quote each argument as a literal.
func shellCommand(argv []string) string {
	parts := make([]string, len(argv))
	for n, arg := range argv {
		parts[n] = "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
	}
	return strings.Join(parts, " ")
}
