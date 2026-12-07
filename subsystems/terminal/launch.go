package terminal

import (
	"context"

	"ofam.dev/matomeru/ext/daemon"
)

// PaneLaunch describes a pane to open with a configured harness. An empty
// Harness runs the daemon's default shell.
type PaneLaunch struct {
	ID      string
	Harness string
	Cwd     string
	Prompt  string
	Env     map[string]string
}

// PaneLauncher starts panes in an existing daemon.
type PaneLauncher struct {
	client *daemon.Client
}

// NewPaneLauncher targets the same daemon as NewDaemonClient.
func NewPaneLauncher(socket string) *PaneLauncher {
	return &PaneLauncher{client: daemon.Connect(socket)}
}

// Launch opens the pane or reuses the daemon's pane with the same ID.
func (l *PaneLauncher) Launch(spec PaneLaunch) error {
	return l.client.Launch(context.Background(), spec.ID, spec.Harness, spec.Cwd, spec.Prompt, spec.Env)
}
