package terminal

import "ofam.dev/matomeru/subsystems/values"

// readFrame assembles one projection-ready buffer using the live screen and
// current process metadata. Each RPC can fail independently.
func (e *engine) readFrame(paneID string) values.TerminalBuffer {
	screen, snapshotErr := e.Snapshot(paneID, 0)
	status, statusErr := e.Status(paneID)
	errorText := ""
	switch {
	case snapshotErr != nil:
		errorText = snapshotErr.Error()
	case statusErr != nil:
		errorText = statusErr.Error()
	}
	return screen.withStatus(paneID, status, errorText)
}

func (b ScreenBuffer) withStatus(paneID string, status PaneStatus, errorText string) values.TerminalBuffer {
	size := b.Size()
	if size == (values.Size{}) {
		size = status.Size
	}
	title := b.Title()
	if title == "" {
		title = status.Title
	}
	return values.NewTerminalBuffer(paneID, b.lines, b.styled, b.scrollback, size).
		WithCursor(b.cursor.X, b.cursor.Y, b.cursor.Visible).
		WithStatus(title, status.Running, status.HookState, errorText)
}
