package terminal

import (
	"context"

	"ofam.dev/matomeru/ext/daemon"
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
	return daemonClient{client: daemon.Connect(socketPath)}
}

// DaemonSocket resolves socketPath as the daemon does, and reports whether
// a socket exists there.
func DaemonSocket(socketPath string) (string, bool) {
	return daemon.Socket(socketPath)
}

func (d daemonClient) Snapshot(paneID string) (ScreenBuffer, bool, error) {
	frame, found, err := d.client.Snapshot(context.Background(), paneID)
	if err != nil || !found {
		return ScreenBuffer{}, false, err
	}
	return NewScreenBuffer(ScreenSpec{
		PaneID: paneID, Lines: frame.Plain, Styled: frame.Styled, Scrollback: frame.Scrollback,
		Size: values.Size{Width: frame.Cols, Height: frame.Rows}, Title: frame.Title,
		Cursor: Cursor{X: frame.CursorX, Y: frame.CursorY, Visible: frame.CursorVisible},
	}).withInputModes(frame.InputModes()), true, nil
}

func (d daemonClient) Write(paneID string, data []byte) error {
	return d.client.Send(context.Background(), paneID, data)
}

func (d daemonClient) Resize(paneID string, size values.Size) error {
	return d.client.Resize(context.Background(), paneID, size.Width, size.Height)
}

func (d daemonClient) Status(paneID string) (PaneStatus, bool, error) {
	p, found, err := d.client.Status(context.Background(), paneID)
	if err != nil || !found {
		return PaneStatus{}, false, err
	}
	return PaneStatus{
		PaneID: p.ID, Running: !p.Exited, HookState: p.HookState, PID: p.PID,
		ExitCode: p.ExitCode, Title: p.Title, Size: values.Size{Width: p.Cols, Height: p.Rows},
	}, true, nil
}
