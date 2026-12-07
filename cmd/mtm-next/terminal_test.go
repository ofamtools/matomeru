package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "ofam.dev/matomeru/ext/bubbletea"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/terminal"
	"ofam.dev/matomeru/subsystems/values"
)

type terminalTestClient struct {
	size      values.Size
	writes    []string
	resizeErr error
}

func (c *terminalTestClient) Snapshot(id string) (terminal.ScreenBuffer, bool, error) {
	return terminal.NewScreenBuffer(terminal.ScreenSpec{
		PaneID: id, Lines: []string{"shell> "}, Size: c.size,
		Cursor: terminal.Cursor{X: 7, Y: 0, Visible: true},
	}), true, nil
}

func (c *terminalTestClient) Write(_ string, data []byte) error {
	c.writes = append(c.writes, string(data))
	return nil
}

func (c *terminalTestClient) Resize(_ string, size values.Size) error {
	if c.resizeErr != nil {
		return c.resizeErr
	}
	c.size = size
	return nil
}

func (c *terminalTestClient) Status(id string) (terminal.PaneStatus, bool, error) {
	return terminal.PaneStatus{PaneID: id, Size: c.size, Running: true}, true, nil
}

func TestTerminalHostOrdersEffectsAndRejectsStaleFrames(t *testing.T) {
	store, err := records.OpenStore(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	client := &terminalTestClient{}
	peer := terminal.New(client)
	terminal.Register("", peer)
	t.Cleanup(func() { terminal.Remove("") })

	proto := subsystems.NewPrototype(store, nil)
	pane, err := proto.Records().Create("pane", values.Map{"title": "Shell"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(pane.Route("terminal"))
	if err != nil {
		t.Fatal(err)
	}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 100, Height: 24}}
	m, err := mountModel(proto, page, target, "test")
	if err != nil {
		t.Fatal(err)
	}
	init := m.Init()
	if init == nil {
		t.Fatal("mounted terminal did not schedule its initial attach")
	}
	first, attach := m.Update(init())
	m = first.(model)
	if attach == nil {
		t.Fatal("initial attach command is missing")
	}

	// Keep the attach command pending while the host receives a resize,
	// starts input, and receives paste followed by enter.
	for _, msg := range []tea.Msg{
		tea.WindowSizeMsg{Width: 90, Height: 31},
		tea.KeyPressMsg{Code: 'i', Text: "i"},
		tea.PasteMsg{Content: "λ paste"},
		tea.KeyPressMsg{Code: '\r'},
	} {
		next, cmd := m.Update(msg)
		if cmd != nil {
			t.Fatalf("effect or poll raced the pending attach on %T", msg)
		}
		m = next.(model)
	}
	for _, kind := range []string{"pty.attach", "pty.resize", "pty.send", "pty.send"} {
		if attach == nil {
			t.Fatalf("%s command is missing", kind)
		}
		result := attach().(terminalEffectMsg)
		if result.err != nil || result.effect.Kind != kind {
			t.Fatalf("effect = %s (%v), want %s", result.effect.Kind, result.err, kind)
		}
		m.terminal.completeEffect(result)
		attach = m.terminal.effectCmd()
	}
	if attach != nil {
		t.Fatal("terminal host queued an extra effect")
	}
	mounts := m.screen.MountedResources()
	if len(mounts) != 1 || client.size != (values.Size{Width: mounts[0].Width, Height: mounts[0].Height}) {
		t.Fatalf("daemon size %v does not match mounted terminal %v", client.size, mounts)
	}
	if want := []string{"λ paste", "\r"}; !slices.Equal(client.writes, want) {
		t.Fatalf("PTY writes = %q, want %q", client.writes, want)
	}

	if tick := m.terminal.tickCmd(m.screen); tick == nil || m.terminal.tickDelay != 40*time.Millisecond {
		t.Fatalf("input polling delay = %v", m.terminal.tickDelay)
	}
	read := m.terminal.readFrames(terminalTickMsg{id: m.terminal.tickID}, m.screen)
	if read == nil {
		t.Fatal("eligible input terminal did not schedule its frame read")
	}
	stale := read().(terminalFrameMsg)
	next, resize := m.Update(tea.WindowSizeMsg{Width: 89, Height: 31})
	next, _ = next.Update(stale)
	if _, ok := next.(model).screen.TerminalBuffer(pane.Ref().ID); ok || next.View().Cursor != nil {
		t.Fatal("host applied a frame from before the resize")
	}
	if strings.HasPrefix(next.(model).lastEvt, "err:") {
		t.Fatal(next.(model).lastEvt)
	}

	client.resizeErr = errors.New("daemon unavailable")
	if resize == nil {
		t.Fatal("resize after starting a frame read is missing")
	}
	failure := resize().(terminalEffectMsg)
	if failure.err == nil {
		t.Fatal("expected temporary resize failure")
	}
	m = next.(model)
	m.terminal.completeEffect(failure)
	client.resizeErr = nil
	// Advance the retry clock without sleeping. A running frame allows
	// the desired geometry to be applied after the daemon recovers.
	m.terminal.retryGeometry(stale.buffers[0], time.Now().Add(2*time.Second))
	retry := m.terminal.effectCmd()
	if retry == nil {
		t.Fatal("live frame did not trigger the pending resize retry")
	}
	result := retry().(terminalEffectMsg)
	mounts = m.screen.MountedResources()
	if result.err != nil || client.size != (values.Size{Width: mounts[0].Width, Height: mounts[0].Height}) {
		t.Fatalf("recovered daemon size = %v, mounts %v, error %v", client.size, mounts, result.err)
	}
	m.terminal.completeEffect(result)
	next, _ = m.Update(terminalFrameMsg{
		generation: m.terminal.generation,
		buffers:    []values.TerminalBuffer{peer.Frame(pane.Ref().ID)},
	})
	m = next.(model)
	viewport, ok := m.frame.Layout().InnerRectOf(m.frame.FocusID())
	if cursor := m.View().Cursor; !ok || cursor == nil || cursor.X != viewport.X+7 || cursor.Y != viewport.Y {
		t.Fatalf("input cursor = %+v, want pane offset in %+v", cursor, viewport)
	}
	for _, key := range []string{"ctrl+a", "esc"} {
		next, _ = m.step(values.KeyEvent{Key: key}, key)
		m = next.(model)
	}
	if cursor := m.View().Cursor; cursor != nil {
		t.Fatalf("browse mode showed cursor %+v", cursor)
	}
	m.terminal.cancelTick()
}
