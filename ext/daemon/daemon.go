// Package daemon connects to the existing Matomeru daemon's PTY transport.
package daemon

import (
	"context"
	"os"

	mtmdaemon "ofam.dev/matomeru/daemon"
)

// Client talks to an existing daemon without starting it.
type Client struct {
	client *mtmdaemon.Client
}

// Connect uses the daemon's default socket when socketPath is empty.
func Connect(socketPath string) *Client { return &Client{client: mtmdaemon.NewClient(socketPath)} }

// Socket resolves the daemon socket path and reports whether it exists.
func Socket(socketPath string) (string, bool) {
	path := mtmdaemon.ResolveSocketPath(socketPath)
	info, err := os.Stat(path)
	return path, err == nil && info.Mode()&os.ModeSocket != 0
}

// Frame is a snapshot of a hosted pane's visible screen and scrollback.
type Frame struct {
	Plain, Styled, Scrollback []string
	Title                     string
	Cols, Rows                int
	CursorX, CursorY          int
	CursorVisible             bool
	appCursor, bracketedPaste bool
}

// InputModes reports the application's cursor key and paste modes.
func (f Frame) InputModes() (appCursor, bracketedPaste bool) {
	return f.appCursor, f.bracketedPaste
}

// Snapshot reads the pane without changing its attachment or PTY.
func (c *Client) Snapshot(ctx context.Context, paneID string) (Frame, bool, error) {
	frame, found, err := c.client.Snapshot(ctx, paneID)
	if err != nil || !found {
		return Frame{}, false, err
	}
	return Frame{
		Plain: frame.Plain, Styled: frame.Lines, Scrollback: frame.Scrollback, Title: frame.Title,
		Cols: frame.Cols, Rows: frame.Rows, CursorX: frame.Cursor.X, CursorY: frame.Cursor.Y,
		CursorVisible: frame.Cursor.Shape != 0,
		appCursor:     frame.AppCursorKeys, bracketedPaste: frame.BracketedPaste,
	}, true, nil
}

// Send writes input bytes to the pane.
func (c *Client) Send(ctx context.Context, paneID string, data []byte) error {
	return c.client.Write(ctx, paneID, data)
}

// Resize changes the hosted terminal's size.
func (c *Client) Resize(ctx context.Context, paneID string, cols, rows int) error {
	return c.client.Resize(ctx, paneID, cols, rows)
}

// PaneStatus describes a running or exited pane.
type PaneStatus struct {
	ID, Title, HookState      string
	Cols, Rows, PID, ExitCode int
	Exited                    bool
}

// Status reads the pane metadata used when attaching. The daemon retains
// the PTY independently of the terminal subsystem's local attachments.
func (c *Client) Status(ctx context.Context, paneID string) (PaneStatus, bool, error) {
	panes, err := c.client.List(ctx)
	if err != nil {
		return PaneStatus{}, false, err
	}
	for _, pane := range panes {
		if pane.ID == paneID {
			return PaneStatus{
				ID: pane.ID, Title: pane.Title, HookState: c.hookState(ctx, paneID), Exited: pane.Exited,
				Cols: pane.Cols, Rows: pane.Rows, PID: pane.PID, ExitCode: pane.ExitCode,
			}, true, nil
		}
	}
	return PaneStatus{}, false, nil
}

func (c *Client) hookState(ctx context.Context, paneID string) string {
	res, err := c.client.Telemetry(ctx, paneID)
	if err != nil || res == nil || res.Telemetry[paneID] == nil {
		return ""
	}
	return res.Telemetry[paneID].State
}
