package subsystems_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/terminal"
	"ofam.dev/matomeru/subsystems/values"
)

func TestLiveTerminalPortal(t *testing.T) {
	_, proto := openPrototypeStore(t)
	_, _, pane := seedPrototypeGraph(t, proto)
	paneID := pane.Ref().ID
	term := startLiveTerminal(t, paneID)

	portal, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	probe := liveTerminalProbe{
		proto: proto, screen: proto.UI().Mount(portal), term: term, paneID: paneID,
		target: values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}},
	}

	effects := probe.step(t, values.LayoutEvent{})
	attach := probe.requireEffect(t, effects, "pty.attach")
	probe.requireViewport(t, attach)
	probe.expectFrame(t, "PTY ready")
	if !strings.Contains(probe.frame.String(), "LIVE") {
		t.Fatalf("live status missing from viewport: %s", probe.frame.String())
	}

	// The left region still navigates. The right region starts in browse mode.
	probe.key(t, "tab")
	probe.key(t, "i")
	probe.requireMode(t, values.TerminalInputMode)
	probe.requireCursor(t, "block")
	for _, key := range []string{"l", "1", "enter"} {
		event := values.KeyEvent{Key: key}
		if eval := proto.Actions().Evaluate(event, probe.screen); eval.Outcome() != values.OutcomePassThrough {
			t.Fatalf("%q evaluated to %v, want PTY pass-through", key, eval.Outcome())
		}
		probe.requireEffect(t, probe.step(t, event), "pty.send")
	}
	probe.expectFrame(t, "echo: l1")
	probe.requireNoPTYEffects(t, probe.key(t, "ctrl+a"))
	probe.requireMode(t, values.TerminalLeaderMode)
	probe.requireNoPTYEffects(t, probe.key(t, "esc"))
	probe.requireMode(t, values.TerminalBrowseMode)
	probe.requireCursor(t, "hidden")

	probe.key(t, "enter")
	probe.key(t, "ctrl+a")
	literal := probe.requireEffect(t, probe.key(t, "ctrl+a"), "pty.send")
	if encoded := terminal.EncodeKey(literal.Key); !slices.Equal(encoded, []byte{0x01}) {
		t.Fatalf("literal leader encoded to %x", encoded)
	}
	probe.requireMode(t, values.TerminalInputMode)
	probe.key(t, "enter")
	probe.expectFrame(t, " 01")
	// The app's capture bindings still operate elsewhere. Ctrl+C belongs to
	// the PTY in live mode, along with ordinary digits, text, and paste.
	if got := proto.Actions().Evaluate(values.KeyEvent{Key: "ctrl+c"}, probe.screen).Outcome(); got != values.OutcomePassThrough {
		t.Fatalf("Ctrl+C in terminal = %v", got)
	}

	probe.key(t, "ctrl+a")
	probe.requireEffect(t, probe.key(t, "z"), "pty.resize")
	if probe.screen.ActiveRoute().View != "terminal" {
		t.Fatalf("zoom opened %s", probe.screen.ActiveRoute().Key())
	}
	probe.requireMode(t, values.TerminalBrowseMode)
	probe.key(t, "z")
	if probe.screen.ActiveRoute().View != "portal" {
		t.Fatalf("zoom return opened %s", probe.screen.ActiveRoute().Key())
	}
	probe.requireMode(t, values.TerminalBrowseMode)
	probe.key(t, "enter")
	probe.key(t, "ctrl+a")
	probe.key(t, "2")
	if probe.screen.ActiveRoute().View != "terminal" {
		t.Fatalf("leader tab 2 selected %s", probe.screen.ActiveRoute().Key())
	}
	probe.key(t, "z")
	probe.requireMode(t, values.TerminalBrowseMode)

	probe.target.Size = values.Size{Width: 104, Height: 23}
	resize := probe.requireEffect(t, probe.step(t, values.LayoutEvent{}), "pty.resize")
	probe.requireViewport(t, resize)
	if resize.Width >= attach.Width || resize.Height >= attach.Height {
		t.Fatalf("shrinking host did not shrink PTY: attach=%+v resize=%+v", attach, resize)
	}

	probe.key(t, "i")
	probe.requireEffect(t, probe.step(t, values.KeyEvent{Key: "paste", Text: "history"}), "pty.send")
	probe.key(t, "enter")
	probe.expectFrame(t, "history 60")
	probe.key(t, "ctrl+a")
	probe.requireNoPTYEffects(t, probe.key(t, "ctrl+u"))
	probe.requireMode(t, values.TerminalBrowseMode)
	if strings.Contains(probe.frame.String(), "history 60") || !strings.Contains(probe.frame.String(), "SCROLL -12") {
		t.Fatalf("scrollback did not move the visible viewport: %s", probe.frame.String())
	}
	probe.requireNoPTYEffects(t, probe.key(t, "G"))
	if !strings.Contains(probe.frame.String(), "history 60") {
		t.Fatalf("G did not restore the live viewport: %s", probe.frame.String())
	}

	probe.key(t, "i")
	probe.key(t, "ctrl+a")
	probe.key(t, "h")
	if probe.screen.TerminalInputPane() != "" {
		t.Fatal("leader navigation left typing active")
	}
	probe.requireNoPTYEffects(t, probe.key(t, "j"))
	probe.requireEffect(t, probe.key(t, "enter"), "pty.detach")
	if len(term.Attached()) != 0 {
		t.Fatalf("still attached: %v", term.Attached())
	}
	if status, err := term.Status(paneID); err != nil || !status.Running {
		t.Fatalf("detach must leave the daemon PTY running: %+v (%v)", status, err)
	}
}

func startLiveTerminal(t *testing.T, paneID string) *terminal.Terminal {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "mtm-live-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("HOME", dir)
	t.Setenv("MTM_CONFIG_DIR", dir)
	t.Setenv("XDG_DATA_HOME", dir)
	socket := filepath.Join(dir, "live.sock")
	srv, err := daemon.New(daemon.Config{SocketPath: socket, SchedulerInterval: -1})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })

	const command = `stty -echo
printf 'PTY ready\n'
while IFS= read -r line; do
  if [ "$line" = history ]; then
    i=1
    while [ "$i" -le 60 ]; do
      printf 'history %s\n' "$i"
      i=$((i + 1))
    done
  else
    printf 'echo: %s\n' "$line"
    printf '%s' "$line" | od -An -v -t x1
  fi
done`
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := daemon.NewClient(socket).Open(ctx, daemon.OpenRequest{ID: paneID, Cmd: command, Cwd: dir, Cols: 60, Rows: 10}); err != nil {
		t.Fatal(err)
	}
	return terminal.New(terminal.NewDaemonClient(socket))
}

type liveTerminalProbe struct {
	proto  *subsystems.Prototype
	term   *terminal.Terminal
	paneID string
	screen values.Screen
	frame  values.Frame
	target values.RenderTarget
}

func (p *liveTerminalProbe) key(t *testing.T, key string) []values.Effect {
	t.Helper()
	return p.step(t, values.KeyEvent{Key: key})
}

func (p *liveTerminalProbe) step(t *testing.T, input values.InputEvent) []values.Effect {
	t.Helper()
	screen, frame, effects, err := p.proto.Step(p.screen, input, p.target)
	if err != nil {
		t.Fatalf("step %T: %v", input, err)
	}
	p.screen, p.frame = screen, frame
	for _, effect := range effects {
		p.apply(t, effect)
	}
	return effects
}

func (p *liveTerminalProbe) apply(t *testing.T, effect values.Effect) {
	t.Helper()
	var err error
	size := values.Size{Width: effect.Width, Height: effect.Height}
	switch effect.Kind {
	case "pty.attach":
		_, err = p.term.Attach(effect.PaneID, size)
	case "pty.resize":
		err = p.term.Resize(effect.PaneID, size)
	case "pty.send":
		err = p.term.SendKey(effect.PaneID, effect.Key)
	case "pty.detach":
		err = p.term.Detach(effect.PaneID)
	}
	if err != nil {
		t.Fatalf("%s %s: %v", effect.Kind, effect.PaneID, err)
	}
}

func (p *liveTerminalProbe) expectFrame(t *testing.T, text string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		buffer := p.term.Frame(p.paneID)
		if buffer.Error() != "" {
			t.Fatal(buffer.Error())
		}
		if !strings.Contains(strings.Join(buffer.Lines(), "\n"), text) {
			continue
		}
		p.requireNoPTYEffects(t, p.step(t, values.NewTerminalFrameEvent(buffer)))
		if !strings.Contains(p.frame.String(), text) {
			t.Fatalf("daemon frame contained %q but projected frame did not: %s", text, p.frame.String())
		}
		return
	}
	t.Fatalf("PTY did not show %q", text)
}

func (p *liveTerminalProbe) requireViewport(t *testing.T, effect values.Effect) {
	t.Helper()
	layer := p.screen.Top()
	regions := layer.Page().Regions()
	region := regions[len(regions)-1]
	outerID := values.RegionNodeID(layer.Z(), region.ID())
	nodeID := outerID
	for {
		child, ok := region.InnerTabs().ActivePage()
		if !ok {
			break
		}
		region, _ = child.FocusedRegion()
		nodeID = values.InnerRegionPrefix(nodeID) + region.ID()
	}
	inner, ok := p.frame.Layout().InnerRectOf(nodeID + "/view")
	if !ok || inner.W <= 0 || inner.H <= 0 || effect.Width != inner.W || effect.Height != inner.H {
		t.Fatalf("%s dimensions %+v differ from terminal viewport %+v (present %t)", effect.Kind, effect, inner, ok)
	}
	outer, _ := p.frame.Layout().RectOf(outerID)
	if inner.W >= outer.W || inner.H >= outer.H {
		t.Fatalf("terminal viewport %+v includes outer chrome %+v", inner, outer)
	}
	status, err := p.term.Status(p.paneID)
	if err != nil || status.Size != (values.Size{Width: inner.W, Height: inner.H}) {
		t.Fatalf("daemon viewport = %+v (%v), want %+v", status.Size, err, inner)
	}
}

func (p *liveTerminalProbe) requireMode(t *testing.T, want string) {
	t.Helper()
	page, focus := p.screen.Top().Page().FocusedLeaf()
	region, ok := page.TerminalRegion(focus)
	if !ok || region.LocalMode() != want {
		t.Fatalf("%s focused with mode %q, want %s", focus.ID(), region.LocalMode(), want)
	}
}

func (p *liveTerminalProbe) requireCursor(t *testing.T, want string) {
	t.Helper()
	x, y, shape := p.frame.Cursor()
	if shape != want {
		t.Fatalf("cursor shape = %q, want %q", shape, want)
	}
	if want == "hidden" {
		return
	}
	rect, ok := p.frame.Layout().InnerRectOf(p.frame.FocusID())
	if !ok || x < rect.X || y < rect.Y || x >= rect.X+rect.W || y >= rect.Y+rect.H {
		t.Fatalf("cursor %d,%d outside focused terminal viewport %+v", x, y, rect)
	}
}

func (p *liveTerminalProbe) requireEffect(t *testing.T, effects []values.Effect, kind string) values.Effect {
	t.Helper()
	for _, effect := range effects {
		if effect.Kind == kind && effect.PaneID == p.paneID {
			return effect
		}
	}
	t.Fatalf("expected %s on %s, got %+v", kind, p.paneID, effects)
	return values.Effect{}
}

func (p *liveTerminalProbe) requireNoPTYEffects(t *testing.T, effects []values.Effect) {
	t.Helper()
	for _, effect := range effects {
		if strings.HasPrefix(effect.Kind, "pty.") {
			t.Fatalf("expected local terminal interaction, got effect %+v", effect)
		}
	}
}
