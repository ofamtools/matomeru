// Package terminal is the clean-room terminal subsystem: one Terminal over a
// PTY host (the live daemon, or any Client) that attaches to panes, reads
// their screens, sends them keys and resizes them. A pane's PTY belongs to
// its host: attaching and detaching never start or stop it.
package terminal

import "ofam.dev/matomeru/subsystems/values"

// Terminal is the terminal subsystem's entry point: Attach, Snapshot, Send,
// Resize, Detach and Status by pane id.
type Terminal struct {
	engine *engine
}

// New returns the terminal subsystem over client.
func New(client Client) *Terminal { return &Terminal{engine: newEngine(client)} }

// Attach joins pane paneID at size (a zero size keeps the pane's own) and
// returns the Session that drives it.
func (t *Terminal) Attach(paneID string, size values.Size) (Session, error) {
	return t.engine.Attach(paneID, size)
}

// Snapshot reads pane paneID's screen: its visible rows, or with lines > 0
// the last lines rows of its history and screen together.
func (t *Terminal) Snapshot(paneID string, lines int) (ScreenBuffer, error) {
	return t.engine.Snapshot(paneID, lines)
}

// Send writes keys to pane paneID as typed input.
func (t *Terminal) Send(paneID string, keys string) error { return t.engine.Send(paneID, keys) }

// Frame takes a snapshot and reads status for projection into Screen.
func (t *Terminal) Frame(paneID string) values.TerminalBuffer {
	return t.engine.readFrame(paneID)
}

// SendKey writes one input event using the terminal's current keyboard modes.
func (t *Terminal) SendKey(paneID string, key values.KeyEvent) error {
	return t.engine.sendKey(paneID, key)
}

// Resize sets pane paneID's terminal size.
func (t *Terminal) Resize(paneID string, size values.Size) error {
	return t.engine.Resize(paneID, size)
}

// Detach leaves pane paneID; its PTY keeps running in its host.
func (t *Terminal) Detach(paneID string) error { return t.engine.Detach(paneID) }

// Status reports whether pane paneID runs, its process and its hook state.
func (t *Terminal) Status(paneID string) (PaneStatus, error) { return t.engine.Status(paneID) }

// Attached lists the panes this instance is attached to, sorted.
func (t *Terminal) Attached() []string { return t.engine.Attached() }
