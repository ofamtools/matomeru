package terminal

import (
	"context"
	"os"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/subsystems/values"
)

// daemonClient is the Client over the live mtm daemon's PTYs.
type daemonClient struct {
	client *daemon.Client
}

// NewDaemonClient returns the Client over the daemon listening on
// socketPath (the daemon's own default socket when empty). It only talks to
// a daemon that is already there: it never starts one.
func NewDaemonClient(socketPath string) Client {
	return daemonClient{client: daemon.NewClient(socketPath)}
}

// DaemonSocket resolves socketPath as the daemon does, and reports whether
// a socket exists there.
func DaemonSocket(socketPath string) (string, bool) {
	path := daemon.ResolveSocketPath(socketPath)
	info, err := os.Stat(path)
	return path, err == nil && info.Mode()&os.ModeSocket != 0
}

func (d daemonClient) Snapshot(paneID string) (ScreenBuffer, bool, error) {
	frame, found, err := d.client.Snapshot(context.Background(), paneID)
	if err != nil || !found {
		return ScreenBuffer{}, false, err
	}
	return NewScreenBuffer(ScreenSpec{
		PaneID: paneID, Lines: frame.Plain, Styled: frame.Lines, Scrollback: frame.Scrollback,
		Size: values.Size{Width: frame.Cols, Height: frame.Rows}, Title: frame.Title,
		// A hidden cursor has the zero shape.
		Cursor: Cursor{X: frame.Cursor.X, Y: frame.Cursor.Y, Visible: frame.Cursor.Shape != 0},
	}), true, nil
}

func (d daemonClient) Write(paneID string, data []byte) error {
	return d.client.Write(context.Background(), paneID, data)
}

func (d daemonClient) Resize(paneID string, size values.Size) error {
	return d.client.Resize(context.Background(), paneID, size.Width, size.Height)
}

func (d daemonClient) Status(paneID string) (PaneStatus, bool, error) {
	panes, err := d.client.List(context.Background())
	if err != nil {
		return PaneStatus{}, false, err
	}
	for _, p := range panes {
		if p.ID == paneID {
			return PaneStatus{
				PaneID: p.ID, Running: !p.Exited, HookState: d.hookState(paneID), PID: p.PID,
				ExitCode: p.ExitCode, Title: p.Title, Size: values.Size{Width: p.Cols, Height: p.Rows},
			}, true, nil
		}
	}
	return PaneStatus{}, false, nil
}

// hookState is the state paneID's agent hooks last reported, or "" when it
// has none (a plain shell) or telemetry cannot be read.
func (d daemonClient) hookState(paneID string) string {
	res, err := d.client.Telemetry(context.Background(), paneID)
	if err != nil || res == nil || res.Telemetry[paneID] == nil {
		return ""
	}
	return res.Telemetry[paneID].State
}
