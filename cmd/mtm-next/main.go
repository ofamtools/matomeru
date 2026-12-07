package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/filesystem"
	"ofam.dev/matomeru/subsystems/terminal"
	"ofam.dev/matomeru/subsystems/values"
	ochazuketea "ofam.dev/ochazuke/tea"
)

type chordTimeoutMsg struct{ token uint64 }

type previewSettleMsg struct{ event values.SettleEvent }

type model struct {
	proto   *subsystems.Prototype
	screen  values.Screen
	frame   values.Frame
	target  values.RenderTarget
	dbMode  string
	lastEvt string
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
	screen := proto.UI().Mount(page)
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		return model{}, err
	}
	screen = screen.WithLayout(frame.Layout())
	return model{
		proto:   proto,
		screen:  screen,
		frame:   frame,
		target:  target,
		dbMode:  dbMode,
		lastEvt: statusHelp(dbMode, "ready", screen, nil),
	}, nil
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h := max(6, msg.Height-1)
		m.target.Size = values.Size{Width: msg.Width, Height: h}
		if frame, err := m.proto.Rendering().Paint(m.proto.UI().Project(m.screen), m.target); err == nil {
			m.frame = frame
			m.screen = m.screen.WithLayout(frame.Layout())
		}
		return m, nil

	case chordTimeoutMsg:
		return m.step(values.TimeoutEvent{Token: msg.token}, "timeout")

	case previewSettleMsg:
		return m.step(msg.event, "settle")

	case tea.KeyPressMsg:
		k := tea.Key(msg)
		name := ochazuketea.KeyName(k)
		return m.step(values.KeyEvent{Key: name, Text: k.Text}, name)
	}
	return m, nil
}

func (m model) step(ev values.InputEvent, label string) (tea.Model, tea.Cmd) {
	next, frame, fx, err := m.proto.Step(m.screen, ev, m.target)
	if err != nil {
		m.lastEvt = "err: " + err.Error()
		return m, nil
	}
	m.screen = next
	m.frame = frame

	var cmds []tea.Cmd
	var fxNotes []string
	for _, e := range fx {
		switch e.Kind {
		case "quit":
			return m, tea.Quit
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
	m.lastEvt = statusHelp(m.dbMode, label, m.screen, fxNotes)
	return m, tea.Batch(cmds...)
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
	parts = append(parts, "1:Tasks 2:Portal 3:Rich 4:Explorer 5:Configs 6:Inbox 7:Files 8:AI 9:Runner ::Palette ?:Help q:Quit")
	return strings.Join(parts, " │ ")
}

func (m model) View() tea.View {
	v := tea.NewView(m.frame.String() + "\n" + m.lastEvt)
	v.AltScreen = true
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
	_, _ = proto.Messaging().Send(p2.Ref().ID, p1.Ref().ID, "note", "mtm-next ready: try keys 1-9, : palette, / filter, [ ] paging, and ? help.", l2.Ref())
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

func main() {
	dbPath := flag.String("db", "", "path to a specific SQLite DB")
	live := flag.Bool("live", false, "open live ~/.local/share/matomeru/mtm.db directly")
	snapshot := flag.Bool("snapshot", false, "open a safe temporary copy of live ~/.local/share/matomeru/mtm.db")
	dirFlag := flag.String("dir", "", "root directory for the filesystem browser (defaults to cwd)")
	configDir := flag.String("config-dir", "", "directory for persisted live config edits (defaults to in-memory)")
	theme := flag.String("theme", "", "ochazuke theme preset name")
	socket := flag.String("socket", "", "Matomeru daemon socket path for terminal peer")
	serveMCP := flag.String("serve-mcp", "", "optional HTTP listen address (e.g. 127.0.0.1:64999) for clean-room MCP JSON-RPC")
	smoke := flag.Bool("smoke", false, "cycle all 9 pages, command palette, and help non-interactively and exit")
	flag.Parse()

	path, mode, cleanup, err := resolveDB(*dbPath, *live, *snapshot)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer cleanup()

	if *dirFlag != "" {
		filesystem.Register(filesystem.DefaultKey, filesystem.New(*dirFlag))
	}
	terminal.Register(terminal.DefaultKey, terminal.New(terminal.NewDaemonClient(*socket)))

	store, err := data.Open(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()

	cfg, err := config.New(*configDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	if mode == "demo" {
		seedDemo(proto)
	}

	if *serveMCP != "" {
		srv := &http.Server{Addr: *serveMCP, Handler: proto.Serving().Handler()}
		go func() {
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				fmt.Fprintf(os.Stderr, "mcp server error: %v\n", err)
			}
		}()
	}

	m, err := newModel(proto, *theme, mode)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *smoke {
		if err := runSmoke(m); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
