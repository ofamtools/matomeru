package daemon

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"strings"

	mtmdaemon "ofam.dev/matomeru/daemon"
)

// Launch starts a configured harness in the existing daemon. An already
// launched ID represents the same pane, including after the process exits.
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

	status, err := c.client.Status(ctx)
	if err != nil {
		return err
	}
	mcpURL := ""
	if status.MCPURL != "" {
		mcpURL = status.MCPURL + "/mcp/" + url.PathEscape(id)
	}
	config := mtmdaemon.DefaultConfigDir()
	cmd, launchEnv, _, err := mtmdaemon.ResolveHarnessLaunchWithPrompt(config, harness, mcpURL, id, "", prompt)
	if err != nil {
		return err
	}
	// A bare executable from the resolver's fallback is one program name.
	// Preserve that meaning when the PTY host passes it through its shell.
	if cmd == strings.ToLower(strings.TrimSpace(harness)) {
		path, err := exec.LookPath(cmd)
		if err != nil {
			return fmt.Errorf("launch harness %q: %w", harness, err)
		}
		cmd = "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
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
