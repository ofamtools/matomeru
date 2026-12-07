package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "ofam.dev/matomeru/ext/bubbletea"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/terminal"
	"ofam.dev/matomeru/subsystems/values"
)

type chordTimeoutMsg struct{ token uint64 }

type previewSettleMsg struct{ event values.SettleEvent }

type model struct {
	proto    *subsystems.Prototype
	screen   values.Screen
	frame    values.Frame
	target   values.RenderTarget
	dbMode   string
	lastEvt  string
	terminal terminalHost
}

func newModel(proto *subsystems.Prototype, theme, dbMode string) (model, error) {
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		return model{}, err
	}
	target := values.RenderTarget{
		Surface: values.SurfaceTerminal,
		Theme:   theme,
		Size:    values.Size{Width: 120, Height: 34},
	}
	return mountModel(proto, page, target, dbMode)
}

func mountModel(proto *subsystems.Prototype, page values.Page, target values.RenderTarget, dbMode string) (model, error) {
	screen, frame, effects, err := proto.Step(proto.UI().Mount(page), values.LayoutEvent{}, target)
	if err != nil {
		return model{}, err
	}
	host := terminalHost{ctx: context.Background()}
	for _, effect := range effects {
		host.enqueue(effect)
	}
	return model{
		proto:    proto,
		screen:   screen,
		frame:    frame,
		target:   target,
		dbMode:   dbMode,
		lastEvt:  statusHelp(dbMode, "ready", screen, nil),
		terminal: host,
	}, nil
}

func (m model) Init() tea.Cmd {
	if len(m.terminal.queue) == 0 && len(m.screen.MountedResources()) == 0 {
		return nil
	}
	return func() tea.Msg { return terminalStartMsg{} }
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.target.Size = values.Size{Width: max(1, msg.Width), Height: max(1, msg.Height-1)}
		return m.step(values.LayoutEvent{}, "")

	case terminalStartMsg:
		return m.withCommands(nil)

	case terminalEffectMsg:
		return m.finishTerminalEffect(msg)

	case terminalTickMsg:
		cmd := m.terminal.readFrames(msg, m.screen)
		return m, cmd

	case terminalFrameMsg:
		return m.receiveTerminalFrames(msg)

	case chordTimeoutMsg:
		return m.step(values.TimeoutEvent{Token: msg.token}, "timeout")

	case previewSettleMsg:
		return m.step(msg.event, "settle")

	case tea.KeyPressMsg:
		k := msg.Key()
		name := tea.KeyName(msg)
		return m.step(values.KeyEvent{Key: name, Text: k.Text}, name)

	case tea.PasteMsg:
		return m.step(values.KeyEvent{Key: "paste", Text: msg.Content}, "paste")
	}
	return m, nil
}

func (m model) step(ev values.InputEvent, label string) (tea.Model, tea.Cmd) {
	cmds, quit := m.applyEvent(ev, label, nil)
	if quit {
		m.terminal.cancelTick()
		return m, tea.Quit
	}
	return m.withCommands(cmds)
}

func (m model) withCommands(cmds []tea.Cmd) (tea.Model, tea.Cmd) {
	cmds = append(cmds, m.terminal.effectCmd(), m.terminal.tickCmd(m.screen))
	return m, tea.Batch(cmds...)
}

func (m *model) applyEvent(ev values.InputEvent, label string, cmds []tea.Cmd) ([]tea.Cmd, bool) {
	next, frame, fx, err := m.proto.Step(m.screen, ev, m.target)
	if err != nil {
		m.lastEvt = "err: " + err.Error()
		return cmds, false
	}
	m.screen = next
	m.frame = frame

	var fxNotes []string
	for _, e := range fx {
		switch e.Kind {
		case "quit":
			return cmds, true
		case "pty.attach", "pty.detach", "pty.resize", "pty.send", "pty.spawn":
			m.terminal.enqueue(e)
			fxNotes = append(fxNotes, e.Kind)
		case "timeout":
			tok := e.Token
			cmds = append(cmds, tea.Tick(time.Second, func(time.Time) tea.Msg {
				return chordTimeoutMsg{token: tok}
			}))
		case values.EffectPreviewSettle:
			settle := values.SettleEvent{RegionID: e.NodeID, Kind: e.Ref.Kind, Token: e.Token}
			cmds = append(cmds, tea.Tick(e.Delay, func(time.Time) tea.Msg {
				return previewSettleMsg{event: settle}
			}))
			fxNotes = append(fxNotes, e.Kind)
		default:
			if e.PaneID != "" {
				fxNotes = append(fxNotes, fmt.Sprintf("%s(%s)", e.Kind, e.PaneID))
			} else {
				fxNotes = append(fxNotes, e.Kind)
			}
		}
	}
	if label != "" {
		m.lastEvt = statusHelp(m.dbMode, label, m.screen, fxNotes)
	}
	return cmds, false
}

func statusHelp(dbMode, keyLabel string, screen values.Screen, fxNotes []string) string {
	parts := []string{
		"mtm-next[" + dbMode + "]",
		"key=" + keyLabel,
		fmt.Sprintf("Z=%d", screen.Top().Z()),
		"route=" + screen.ActiveRoute().Key(),
	}
	if !screen.Chord().Idle() {
		parts = append(parts, "chord="+strings.Join(screen.Chord().Keys(), " "))
	}
	if len(fxNotes) > 0 {
		parts = append(parts, "fx="+strings.Join(fxNotes, ","))
	}
	parts = append(parts, "g p:Pages 1:Tasks 2:Portal 3:Rich 4:Explorer 5:Configs 6:Inbox 7:Files 8:AI 9:Runner ::Palette ?:Help ctrl+q:Quit")
	return strings.Join(parts, " │ ")
}

func (m model) View() tea.View {
	v := tea.NewView(m.frame.String() + "\n" + m.lastEvt)
	v.AltScreen = true
	v.Cursor = tea.NewCursor(m.frame.Cursor())
	return v
}

func defaultLiveDBPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "matomeru", "mtm.db")
}

func copyDBSnapshot(src string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "mtm-next-snapshot-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	dst := filepath.Join(dir, "mtm.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		inPath := src + suffix
		in, err := os.Open(inPath)
		if err != nil {
			if os.IsNotExist(err) && suffix != "" {
				continue
			}
			cleanup()
			return "", nil, err
		}
		out, err := os.Create(dst + suffix)
		if err != nil {
			in.Close()
			cleanup()
			return "", nil, err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		in.Close()
		if copyErr != nil || closeErr != nil {
			cleanup()
			if copyErr != nil {
				return "", nil, copyErr
			}
			return "", nil, closeErr
		}
	}
	return dst, cleanup, nil
}

func seedDemo(proto *subsystems.Prototype) {
	rec := proto.Records()
	t1, _ := rec.Create("task", values.Map{"title": "Auth token refresh", "workStatus": "active", "priority": "P1", "description": "Rotate OAuth tokens cleanly before expiry"})
	t2, _ := rec.Create("task", values.Map{"title": "Build clean-room subsystems", "workStatus": "active", "priority": "P1", "description": "Encapsulated subsystems with SQLite paging, config JSON pages, and AI Tools Hub"})
	t3, _ := rec.Create("task", values.Map{"title": "Clean up stale worktrees", "workStatus": "open", "priority": "P3", "description": "Reclaim disk space after PR merges"})
	t4, _ := rec.Create("task", values.Map{"title": "Z-index modal isolation", "workStatus": "done", "priority": "P1", "description": "Top Z layer always traps focus & bindings"})

	l1, _ := rec.Create("lane", values.Map{"title": "Auth refactor lane", "laneStatus": "running", "branch": "feat/auth-refresh"})
	l2, _ := rec.Create("lane", values.Map{"title": "Subsystems parity lane", "laneStatus": "review", "branch": "refactor/encapsulated-subsystems-architecture"})
	l3, _ := rec.Create("lane", values.Map{"title": "AI Tools Hub lane", "laneStatus": "done", "branch": "feat/subsystems-ai-management"})
	p1, _ := rec.Create("pane", values.Map{"title": "Orchestrator", "runStatus": "running"})
	p2, _ := rec.Create("pane", values.Map{"title": "Codex Sol Worker", "runStatus": "idle"})

	_, _ = l1.Relate("track", t1.Ref())
	_, _ = l2.Relate("track", t2.Ref())
	_, _ = l3.Relate("track", t2.Ref())
	_, _ = l1.Relate("claim", p1.Ref())
	_, _ = l2.Relate("claim", p2.Ref())
	_, _ = proto.Messaging().Send(p2.Ref().ID, p1.Ref().ID, "note", "mtm-next ready: try keys 1-9, : palette, / filter, [ ] page tabs, PgUp/PgDn list paging, and ? help.", l2.Ref())
	_, _ = t3, t4
}

func resolveDB(dbFlag string, live, snapshot bool) (path, mode string, cleanup func(), err error) {
	cleanup = func() {}
	switch {
	case dbFlag != "":
		return dbFlag, "custom", cleanup, nil
	case live:
		p := defaultLiveDBPath()
		if p == "" {
			return "", "", cleanup, fmt.Errorf("cannot locate home directory for --live")
		}
		return p, "live", cleanup, nil
	case snapshot:
		src := defaultLiveDBPath()
		if _, statErr := os.Stat(src); statErr != nil {
			return "", "", cleanup, fmt.Errorf("snapshot source %s: %w", src, statErr)
		}
		dst, fn, copyErr := copyDBSnapshot(src)
		return dst, "snapshot", fn, copyErr
	default:
		dir, mkErr := os.MkdirTemp("", "mtm-next-demo-*")
		if mkErr != nil {
			return "", "", cleanup, mkErr
		}
		return filepath.Join(dir, "mtm.db"), "demo", func() { _ = os.RemoveAll(dir) }, nil
	}
}

func runSmoke(m model) error {
	keys := []string{"j", "2", "4", "5", "6", "7", "8", "9", ":", "esc", "?"}
	cur := tea.Model(m)
	for _, k := range keys {
		cur, _ = cur.(model).step(values.KeyEvent{Key: k, Text: k}, k)
		if strings.HasPrefix(cur.(model).lastEvt, "err:") {
			return fmt.Errorf("smoke step %q failed: %s", k, cur.(model).lastEvt)
		}
	}
	fmt.Println(cur.(model).frame.String())
	fmt.Println(cur.(model).lastEvt)
	return nil
}

func listeningURL(addr *net.TCPAddr) string {
	host, port, _ := net.SplitHostPort(addr.String())
	if addr.IP.IsUnspecified() {
		if addr.IP.To4() != nil {
			host = "127.0.0.1"
		} else {
			host = "::1"
		}
	}
	return "http://" + net.JoinHostPort(host, port)
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("mtm-next", flag.ContinueOnError)
	flags.SetOutput(stdout)
	dbPath := flags.String("db", "", "path to a specific SQLite DB")
	live := flags.Bool("live", false, "open live ~/.local/share/matomeru/mtm.db directly")
	snapshot := flags.Bool("snapshot", false, "open a safe temporary copy of live ~/.local/share/matomeru/mtm.db")
	dirFlag := flags.String("dir", "", "root directory for the filesystem browser (defaults to cwd)")
	configDir := flags.String("config-dir", "", "directory for persisted live config edits (defaults to in-memory)")
	theme := flags.String("theme", "", "ochazuke theme preset name")
	socket := flags.String("socket", "", "Matomeru daemon socket path for terminal peer")
	serveMCP := flags.String("serve-mcp", "", "optional HTTP listen address for MCP and Review Decks")
	serveOnly := flags.Bool("serve-only", false, "serve HTTP without starting the terminal UI")
	baseURL := flags.String("base-url", "", "public base URL for Review Deck links (defaults to the listening URL)")
	smoke := flags.Bool("smoke", false, "cycle all 9 pages, command palette, and help non-interactively and exit")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if *serveOnly && *serveMCP == "" {
		return fmt.Errorf("--serve-only requires --serve-mcp")
	}

	path, mode, cleanup, err := resolveDB(*dbPath, *live, *snapshot)
	if err != nil {
		return err
	}
	defer cleanup()

	if *dirFlag != "" {
		filesystem.Register(filesystem.DefaultKey, filesystem.New(*dirFlag))
	}
	terminal.Register(terminal.DefaultKey, terminal.New(terminal.NewDaemonClient(*socket)))

	store, err := records.OpenStore(path)
	if err != nil {
		return err
	}
	defer store.Close()

	cfg, err := config.New(*configDir)
	if err != nil {
		return err
	}
	var listener net.Listener
	var listenURL string
	if *serveMCP != "" {
		listener, err = net.Listen("tcp", *serveMCP)
		if err != nil {
			return err
		}
		defer listener.Close()
		listenURL = listeningURL(listener.Addr().(*net.TCPAddr))
		if *baseURL == "" {
			*baseURL = listenURL
		}
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	rec := records.New(store)
	launcher := terminal.NewPaneLauncher(*socket)
	spawner := deckSpawner{
		db: absPath, launcher: launcher,
		records: rec.Reader(), creator: rec.Creator(),
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg, subsystems.WithDeckHost(*baseURL, spawner))
	if mode == "demo" {
		seedDemo(proto)
	}
	if *serveOnly {
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		fmt.Fprintln(stdout, "serving mtm-next on "+listenURL)
		return proto.Serving().Serve(ctx, listener)
	}
	if listener != nil {
		serveCtx, cancel := context.WithCancel(ctx)
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			if err := proto.Serving().Serve(serveCtx, listener); err != nil {
				fmt.Fprintf(os.Stderr, "mcp server error: %v\n", err)
			}
		}()
		defer func() {
			cancel()
			<-stopped
		}()
	}

	m, err := newModel(proto, *theme, mode)
	if err != nil {
		return err
	}
	if *smoke {
		return runSmoke(m)
	}
	hostCtx, cancelHost := context.WithCancel(ctx)
	defer cancelHost()
	m.terminal.ctx = hostCtx
	m.terminal.spawn = terminalSpawner{db: absPath, launcher: launcher, creator: rec.Creator()}.Spawn
	_, err = tea.Run(m)
	return err
}
