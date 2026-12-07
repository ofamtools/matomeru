package terminal_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/subsystems/terminal"
	"ofam.dev/matomeru/subsystems/values"
)

// memPane is one pane of the in-memory host.
type memPane struct {
	size       values.Size
	typed      string
	scrollback []string
	running    bool
}

// memClient is an in-memory terminal.Client: what is typed into a pane is
// what its screen shows.
type memClient struct {
	mu    sync.Mutex
	panes map[string]*memPane
}

func newMemClient(ids ...string) *memClient {
	c := &memClient{panes: map[string]*memPane{}}
	for _, id := range ids {
		c.panes[id] = &memPane{size: values.Size{Width: 80, Height: 24}, running: true}
	}
	return c
}

func (c *memClient) Snapshot(id string) (terminal.ScreenBuffer, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.panes[id]
	if !ok {
		return terminal.ScreenBuffer{}, false, nil
	}
	lines := strings.Split(strings.TrimSuffix(p.typed, "\n"), "\n")
	return terminal.NewScreenBuffer(terminal.ScreenSpec{
		PaneID: id, Lines: lines, Scrollback: p.scrollback, Size: p.size,
		Cursor: terminal.Cursor{X: len(lines[len(lines)-1]), Y: len(lines) - 1, Visible: true},
	}), true, nil
}

func (c *memClient) Write(id string, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.panes[id]
	if !ok {
		return errors.New("no pane " + id)
	}
	p.typed += string(data)
	return nil
}

func (c *memClient) Resize(id string, size values.Size) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.panes[id]
	if !ok {
		return errors.New("no pane " + id)
	}
	p.size = size
	return nil
}

func (c *memClient) Status(id string) (terminal.PaneStatus, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.panes[id]
	if !ok {
		return terminal.PaneStatus{}, false, nil
	}
	return terminal.PaneStatus{PaneID: id, Running: p.running, HookState: "idle", PID: 4242, Size: p.size}, true, nil
}

func TestAttachSendSnapshotResizeDetach(t *testing.T) {
	client := newMemClient("p1")
	client.panes["p1"].scrollback = []string{"old 1", "old 2"}
	term := terminal.New(client)

	session, err := term.Attach(" p1 ", values.Size{Width: 120, Height: 40})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if session.PaneID() != "p1" || session.Size() != (values.Size{Width: 120, Height: 40}) {
		t.Errorf("session = %s %v", session.PaneID(), session.Size())
	}
	if got := term.Attached(); !slices.Equal(got, []string{"p1"}) {
		t.Errorf("Attached = %v", got)
	}

	if err := term.Send("p1", "echo hi\nhi\n"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	buf, err := term.Snapshot("p1", 0)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if buf.PaneID() != "p1" || !slices.Equal(buf.Lines(), []string{"echo hi", "hi"}) || buf.Text() != "echo hi\nhi" {
		t.Errorf("buffer = %s %q", buf.PaneID(), buf.Lines())
	}
	if buf.Size() != (values.Size{Width: 120, Height: 40}) {
		t.Errorf("size after attach = %v", buf.Size())
	}
	if cur := buf.Cursor(); cur != (terminal.Cursor{X: 2, Y: 1, Visible: true}) {
		t.Errorf("cursor = %+v", cur)
	}
	if tail, _ := term.Snapshot("p1", 3); !slices.Equal(tail.Lines(), []string{"old 2", "echo hi", "hi"}) {
		t.Errorf("tail 3 = %q", tail.Lines())
	}
	if tail, _ := session.Snapshot(100); len(tail.Lines()) != 4 {
		t.Errorf("tail 100 = %q", tail.Lines())
	}

	if err := term.Resize("p1", values.Size{Width: 90, Height: 30}); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	status, err := term.Status("p1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	want := terminal.PaneStatus{PaneID: "p1", Running: true, HookState: "idle", PID: 4242, Size: values.Size{Width: 90, Height: 30}}
	if status != want {
		t.Errorf("status = %+v, want %+v", status, want)
	}
	if err := term.Resize("p1", values.Size{Width: 0, Height: 30}); err == nil {
		t.Error("Resize to zero width succeeded")
	}

	if err := term.Detach("p1"); err != nil {
		t.Fatalf("Detach: %v", err)
	}
	if len(term.Attached()) != 0 {
		t.Errorf("still attached: %v", term.Attached())
	}
	if err := term.Detach("p1"); !errors.Is(err, terminal.ErrNotAttached) {
		t.Errorf("second Detach = %v, want ErrNotAttached", err)
	}
	// Detaching leaves the pane running in its host.
	if status, err := term.Status("p1"); err != nil || !status.Running {
		t.Errorf("after detach: %+v %v", status, err)
	}
}

func TestSessionDrivesItsPane(t *testing.T) {
	term := terminal.New(newMemClient("p1", "p2"))
	session, err := term.Attach("p2", values.Size{})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if session.Size() != (values.Size{Width: 80, Height: 24}) {
		t.Errorf("a zero size should keep the pane's own, got %v", session.Size())
	}
	if err := session.Send("ls"); err != nil {
		t.Fatal(err)
	}
	if buf, _ := session.Snapshot(0); buf.Text() != "ls" {
		t.Errorf("p2 screen = %q", buf.Text())
	}
	if buf, _ := term.Snapshot("p1", 0); buf.Text() != "" {
		t.Errorf("p1 got p2's keys: %q", buf.Text())
	}
	session, err = session.Resize(values.Size{Width: 50, Height: 10})
	if err != nil || session.Size().Width != 50 {
		t.Errorf("Resize = %v %v", session.Size(), err)
	}
	if status, _ := session.Status(); status.Size.Height != 10 {
		t.Errorf("status size = %v", status.Size)
	}
	if err := session.Detach(); err != nil {
		t.Errorf("Detach: %v", err)
	}
}

func TestUnknownAndEmptyPanes(t *testing.T) {
	term := terminal.New(newMemClient("p1"))
	if _, err := term.Attach("nope", values.Size{}); !errors.Is(err, terminal.ErrNoPane) {
		t.Errorf("Attach unknown = %v", err)
	}
	if _, err := term.Snapshot("nope", 0); !errors.Is(err, terminal.ErrNoPane) {
		t.Errorf("Snapshot unknown = %v", err)
	}
	if _, err := term.Status("nope"); !errors.Is(err, terminal.ErrNoPane) {
		t.Errorf("Status unknown = %v", err)
	}
	if err := term.Send("nope", "x"); err == nil {
		t.Error("Send to an unknown pane succeeded")
	}
	if err := term.Send("  ", "x"); err == nil {
		t.Error("Send to an empty pane id succeeded")
	}
}

func TestNamedInstances(t *testing.T) {
	terminal.Register("mem", terminal.New(newMemClient("p1")))
	t.Cleanup(func() { terminal.Remove("mem") })
	inst, ok := terminal.Get("mem")
	if !ok || !slices.Contains(terminal.Keys(), "mem") {
		t.Fatalf("mem not registered: %v", terminal.Keys())
	}
	if _, err := inst.Status("p1"); err != nil {
		t.Errorf("Status: %v", err)
	}

	terminal.Register("", terminal.New(newMemClient("d1")))
	t.Cleanup(func() { terminal.Remove(terminal.DefaultKey) })
	if err := terminal.Send("d1", "hello"); err != nil {
		t.Fatalf("shorthand Send: %v", err)
	}
	if buf, err := terminal.Snapshot("d1", 0); err != nil || buf.Text() != "hello" {
		t.Errorf("shorthand Snapshot = %q %v", buf.Text(), err)
	}
	if _, err := terminal.Attach("d1", values.Size{Width: 10, Height: 5}); err != nil {
		t.Errorf("shorthand Attach: %v", err)
	}
	if err := terminal.Resize("d1", values.Size{Width: 20, Height: 6}); err != nil {
		t.Errorf("shorthand Resize: %v", err)
	}
	if status, err := terminal.Status("d1"); err != nil || status.Size.Width != 20 {
		t.Errorf("shorthand Status = %+v %v", status, err)
	}
	if !slices.Equal(terminal.Attached(), []string{"d1"}) || terminal.Detach("d1") != nil {
		t.Errorf("shorthand Attached/Detach: %v", terminal.Attached())
	}
}

// TestDaemonClientDrivesALivePTY runs the terminal subsystem against a real
// daemon on a temp socket: a real PTY running cat echoes what Send types.
func TestDaemonClientDrivesALivePTY(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "mtmt-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("HOME", dir)
	socket := filepath.Join(dir, "mtm.sock")
	if _, ok := terminal.DaemonSocket(socket); ok {
		t.Fatal("socket reported before the daemon started")
	}
	srv, err := daemon.New(daemon.Config{SocketPath: socket, SchedulerInterval: -1})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("daemon start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })
	if path, ok := terminal.DaemonSocket(socket); !ok || path != socket {
		t.Fatalf("DaemonSocket = %q %v", path, ok)
	}
	if err := daemon.NewClient(socket).Open(context.Background(), daemon.OpenRequest{ID: "live", Cmd: "cat", Cols: 60, Rows: 10}); err != nil {
		t.Fatalf("open pane: %v", err)
	}

	term := terminal.New(terminal.NewDaemonClient(socket))
	session, err := term.Attach("live", values.Size{Width: 70, Height: 12})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := session.Send("hello from the terminal subsystem\n"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	var buf terminal.ScreenBuffer
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		if buf, err = session.Snapshot(0); err == nil && strings.Count(buf.Text(), "hello from the terminal subsystem") >= 2 {
			break
		}
	}
	if strings.Count(buf.Text(), "hello from the terminal subsystem") < 2 {
		t.Fatalf("cat did not echo the keys (%v); screen:\n%s", err, buf.Text())
	}
	if buf.Size() != (values.Size{Width: 70, Height: 12}) || len(buf.Styled()) != 12 {
		t.Errorf("size = %v, %d styled rows", buf.Size(), len(buf.Styled()))
	}
	status, err := term.Status("live")
	if err != nil || !status.Running || status.PID == 0 || status.Size.Width != 70 {
		t.Errorf("status = %+v %v", status, err)
	}
	if _, err := term.Status("ghost"); !errors.Is(err, terminal.ErrNoPane) {
		t.Errorf("Status ghost = %v", err)
	}
	if err := session.Detach(); err != nil {
		t.Errorf("Detach: %v", err)
	}
	if status, err := term.Status("live"); err != nil || !status.Running {
		t.Errorf("the PTY should outlive its detach: %+v %v", status, err)
	}

	t.Run("application keyboard modes", func(t *testing.T) {
		// Enable application cursor keys and bracketed paste, then print the
		// next 16 bytes verbatim as decimal values for the test to read.
		req := daemon.OpenRequest{
			ID: "modes", Cols: 80, Rows: 8,
			Cmd: `stty raw -echo; printf '\033[?1h\033[?2004hready\r\n'; od -An -tu1 -N 16`,
		}
		if err := daemon.NewClient(socket).Open(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		waitForScreenText(t, term, req.ID, "ready")
		for _, key := range []values.KeyEvent{{Key: "up"}, {Key: "paste", Text: "x"}} {
			if err := term.SendKey(req.ID, key); err != nil {
				t.Fatalf("SendKey(%s): %v", key.Key, err)
			}
		}
		want := "27 79 65 27 91 50 48 48 126 120 27 91 50 48 49 126"
		waitForScreenText(t, term, req.ID, want)
	})
}

func waitForScreenText(t *testing.T, term *terminal.Terminal, paneID, want string) {
	t.Helper()
	var got string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		frame, err := term.Snapshot(paneID, 0)
		if err != nil {
			t.Fatal(err)
		}
		got = strings.Join(strings.Fields(frame.Text()), " ")
		if strings.Contains(got, want) {
			return
		}
	}
	t.Fatalf("pane %s screen = %q, want %q", paneID, got, want)
}

func TestPaneLauncherReusesDaemonPane(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "mtml-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("HOME", dir)
	t.Setenv("MTM_CONFIG_DIR", dir)
	t.Setenv("SHELL", "/bin/sh")
	socket := filepath.Join(dir, "mtm.sock")
	srv, err := daemon.New(daemon.Config{SocketPath: socket, SchedulerInterval: -1})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })

	launcher := terminal.NewPaneLauncher(socket)
	t.Run("default shell", func(t *testing.T) {
		const paneID = "blank-harness"
		if err := launcher.Launch(terminal.PaneLaunch{ID: paneID, Cwd: dir}); err != nil {
			t.Fatal(err)
		}
		term := terminal.New(terminal.NewDaemonClient(socket))
		if err := term.Send(paneID, "printf '%s-%s\\n' terminal default-shell\n"); err != nil {
			t.Fatal(err)
		}
		waitForScreenText(t, term, paneID, "terminal-default-shell")
	})
	spec := terminal.PaneLaunch{
		ID: "review-123", Harness: "sh", Cwd: dir,
		Env: map[string]string{"MTM_TASK_ID": "isolated-task"},
	}
	if err := launcher.Launch(spec); err != nil {
		t.Fatal(err)
	}
	term := terminal.New(terminal.NewDaemonClient(socket))
	before, err := term.Status(spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !before.Running || before.PID == 0 {
		t.Fatalf("launch did not start a running pane: %+v", before)
	}
	if err := launcher.Launch(spec); err != nil {
		t.Fatal(err)
	}
	after, err := term.Status(spec.ID)
	if err != nil || after.PID != before.PID {
		t.Fatalf("repeat launch got PID %d, want %d (%v)", after.PID, before.PID, err)
	}
	if err := term.Send(spec.ID, "pwd -P; printenv MTM_TASK_ID\n"); err != nil {
		t.Fatal(err)
	}
	canonicalDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		frame, err := term.Snapshot(spec.ID, 0)
		if err == nil && slices.Contains(frame.Lines(), canonicalDir) && slices.Contains(frame.Lines(), "isolated-task") {
			return
		}
	}
	t.Fatal("launched pane did not receive the requested cwd and task environment")
}
