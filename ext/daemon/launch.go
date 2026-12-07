package daemon

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"strings"

	mtmdaemon "ofam.dev/matomeru/daemon"
)

// Launch starts a configured harness or the default shell in the existing
// daemon. An already launched ID represents the same pane after exit as well.
func (c *Client) Launch(ctx context.Context, id, harness, cwd, prompt string, env map[string]string) error {
	panes, err := c.client.List(ctx)
	if err != nil {
		return err
	}
	for _, pane := range panes {
		if pane.ID == id {
			return nil
		}
	}

	cmd, launchEnv, err := c.launchCommand(ctx, id, harness, prompt)
	if err != nil {
		return err
	}
	if launchEnv == nil {
		launchEnv = make(map[string]string, len(env))
	}
	for name, value := range env {
		launchEnv[name] = value
	}
	return c.client.Open(ctx, mtmdaemon.OpenRequest{
		ID: id, Cmd: cmd, Cwd: cwd, Cols: 120, Rows: 36, Env: launchEnv,
	})
}

func (c *Client) launchCommand(ctx context.Context, id, harness, prompt string) (string, map[string]string, error) {
	if strings.TrimSpace(harness) == "" {
		// The PTY host resolves its shell when Open receives an empty command.
		return "", nil, nil
	}
	status, err := c.client.Status(ctx)
	if err != nil {
		return "", nil, err
	}
	mcpURL := ""
	if status.MCPURL != "" {
		mcpURL = status.MCPURL + "/mcp/" + url.PathEscape(id)
	}
	config := mtmdaemon.DefaultConfigDir()
	cmd, launchEnv, _, err := mtmdaemon.ResolveHarnessLaunchWithPrompt(config, harness, mcpURL, id, "", prompt)
	if err != nil {
		return "", nil, err
	}
	// A bare executable from the resolver's fallback is one program name.
	// Preserve that meaning when the PTY host passes it through its shell.
	if cmd == strings.ToLower(strings.TrimSpace(harness)) {
		path, err := exec.LookPath(cmd)
		if err != nil {
			return "", nil, fmt.Errorf("launch harness %q: %w", harness, err)
		}
		cmd = "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
	}
	return cmd, launchEnv, nil
}
