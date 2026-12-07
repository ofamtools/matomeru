package terminal

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"ofam.dev/matomeru/subsystems/values"
)

// ErrNoPane is returned for a pane id the host does not hold.
var ErrNoPane = errors.New("terminal: no such pane")

// ErrNotAttached is returned by Detach for a pane that was never attached.
var ErrNotAttached = errors.New("terminal: pane is not attached")

// Client is the PTY host a Terminal drives: the live daemon
// (NewDaemonClient) or any other holder of panes. Snapshot and Status
// report false for a pane the host does not hold.
type Client interface {
	Snapshot(paneID string) (ScreenBuffer, bool, error)
	Write(paneID string, data []byte) error
	Resize(paneID string, size values.Size) error
	Status(paneID string) (PaneStatus, bool, error)
}

// engine runs the terminal operations over one Client and remembers which
// panes are attached, and at what size.
type engine struct {
	client   Client
	mu       sync.RWMutex
	attached map[string]values.Size
}

func newEngine(client Client) *engine {
	return &engine{client: client, attached: map[string]values.Size{}}
}

// pane is paneID trimmed, or an error when it is empty.
func pane(paneID string) (string, error) {
	id := strings.TrimSpace(paneID)
	if id == "" {
		return "", errors.New("terminal: pane id is required")
	}
	return id, nil
}

func (e *engine) Attach(paneID string, size values.Size) (Session, error) {
	status, err := e.Status(paneID)
	if err != nil {
		return Session{}, err
	}
	if size == (values.Size{}) {
		size = status.Size
	} else if err := e.client.Resize(status.PaneID, size); err != nil {
		return Session{}, fmt.Errorf("terminal: attach %s: %w", status.PaneID, err)
	}
	e.remember(status.PaneID, size)
	return Session{paneID: status.PaneID, size: size, engine: e}, nil
}

func (e *engine) remember(paneID string, size values.Size) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.attached[paneID] = size
}

func (e *engine) Snapshot(paneID string, lines int) (ScreenBuffer, error) {
	id, err := pane(paneID)
	if err != nil {
		return ScreenBuffer{}, err
	}
	buf, found, err := e.client.Snapshot(id)
	if err != nil {
		return ScreenBuffer{}, fmt.Errorf("terminal: snapshot %s: %w", id, err)
	}
	if !found {
		return ScreenBuffer{}, fmt.Errorf("%w: %s", ErrNoPane, id)
	}
	return buf.Tail(lines), nil
}

func (e *engine) Send(paneID string, keys string) error {
	id, err := pane(paneID)
	if err != nil {
		return err
	}
	if err := e.client.Write(id, []byte(keys)); err != nil {
		return fmt.Errorf("terminal: send %s: %w", id, err)
	}
	return nil
}

func (e *engine) Resize(paneID string, size values.Size) error {
	id, err := pane(paneID)
	if err != nil {
		return err
	}
	if size.Width <= 0 || size.Height <= 0 {
		return fmt.Errorf("terminal: resize %s: size %dx%d is not positive", id, size.Width, size.Height)
	}
	if err := e.client.Resize(id, size); err != nil {
		return fmt.Errorf("terminal: resize %s: %w", id, err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.attached[id]; ok {
		e.attached[id] = size
	}
	return nil
}

func (e *engine) Detach(paneID string) error {
	id, err := pane(paneID)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.attached[id]; !ok {
		return fmt.Errorf("%w: %s", ErrNotAttached, id)
	}
	delete(e.attached, id)
	return nil
}

func (e *engine) Status(paneID string) (PaneStatus, error) {
	id, err := pane(paneID)
	if err != nil {
		return PaneStatus{}, err
	}
	status, found, err := e.client.Status(id)
	if err != nil {
		return PaneStatus{}, fmt.Errorf("terminal: status %s: %w", id, err)
	}
	if !found {
		return PaneStatus{}, fmt.Errorf("%w: %s", ErrNoPane, id)
	}
	return status, nil
}

func (e *engine) Attached() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return slices.Sorted(maps.Keys(e.attached))
}
