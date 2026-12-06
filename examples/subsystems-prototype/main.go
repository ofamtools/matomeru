package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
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
	lastEvt string
}

func newModel(proto *subsystems.Prototype, theme string) (model, error) {
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		return model{}, err
	}
	target := values.RenderTarget{
		Surface: values.SurfaceTerminal,
		Theme:   theme,
		Size:    values.Size{Width: 110, Height: 30},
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
		lastEvt: "ready · 1 Tasks · 2 Portal · 3 Rich · 4 Explorer · j/k move · [/] pages · / filter · : commands · o open lane · ? help · q quit",
	}, nil
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h := max(6, msg.Height-1) // reserve 1 row for live status bar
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

	case tea.PasteMsg:
		return m.step(values.KeyEvent{Key: "paste", Text: msg.Content}, "paste")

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
	m.lastEvt = m.statusText(label, fxNotes)
	return m, tea.Batch(cmds...)
}

func (m model) statusText(keyLabel string, fxNotes []string) string {
	parts := []string{
		fmt.Sprintf("key=%s", keyLabel),
		fmt.Sprintf("Z=%d", m.screen.Top().Z()),
		fmt.Sprintf("route=%s", m.screen.ActiveRoute().Key()),
	}
	if !m.screen.Chord().Idle() {
		parts = append(parts, "chord="+strings.Join(m.screen.Chord().Keys(), " "))
	}
	if len(fxNotes) > 0 {
		parts = append(parts, "effects="+strings.Join(fxNotes, ","))
	}
	parts = append(parts, "1:Tasks 2:Portal 3:Rich 4:Explorer [ ]:Pages /:Filter ::Commands o:OpenLane ?:Help q:Quit")
	return strings.Join(parts, " │ ")
}

func (m model) View() tea.View {
	v := tea.NewView(m.frame.String() + "\n" + m.lastEvt)
	v.AltScreen = true
	return v
}

func seedDemo(proto *subsystems.Prototype) {
	t1, _ := proto.Records().Create("task", values.Map{"title": "Auth token refresh", "workStatus": "active", "priority": "P1", "description": "Rotate OAuth tokens cleanly before expiry"})
	t2, _ := proto.Records().Create("task", values.Map{"title": "Build rendering pipeline", "workStatus": "open", "priority": "P2", "description": "Terminal ANSI, HTML, text, and JSON adapters"})
	t3, _ := proto.Records().Create("task", values.Map{"title": "Clean up stale worktrees", "workStatus": "open", "priority": "P3", "description": "Reclaim disk space after PR merges"})
	t4, _ := proto.Records().Create("task", values.Map{"title": "Z-index modal isolation", "workStatus": "done", "priority": "P1", "description": "Top Z layer always traps focus & bindings"})

	l1, _ := proto.Records().Create("lane", values.Map{"title": "Auth refactor lane", "laneStatus": "running", "branch": "feat/auth-refresh"})
	l2, _ := proto.Records().Create("lane", values.Map{"title": "Render adapters lane", "laneStatus": "review", "branch": "feat/render-adapters"})
	l3, _ := proto.Records().Create("lane", values.Map{"title": "HTML surface tests", "laneStatus": "planned", "branch": "feat/html-tests"})
	p1, _ := proto.Records().Create("pane", values.Map{"title": "Retooling", "runStatus": "running"})
	p2, _ := proto.Records().Create("pane", values.Map{"title": "Sub-UI Worker", "runStatus": "idle"})

	_, _ = l1.Relate("track", t1.Ref())
	_, _ = l2.Relate("track", t2.Ref())
	_, _ = l3.Relate("track", t2.Ref())
	_, _ = l1.Relate("claim", p1.Ref())
	_, _ = l2.Relate("claim", p2.Ref())
	_ = t3
	_ = t4
}

func main() {
	dbPath := flag.String("db", "", "optional path to an existing mtm.db (defaults to a seeded temp SQLite DB)")
	theme := flag.String("theme", "", "optional ochazuke theme preset name")
	smoke := flag.Bool("smoke", false, "run non-interactive scripted check and exit")
	flag.Parse()

	path := *dbPath
	if path == "" {
		dir, err := os.MkdirTemp("", "mtm-subsystems-tui-*")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer os.RemoveAll(dir)
		path = filepath.Join(dir, "mtm.db")
	}

	store, err := data.Open(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()

	proto := subsystems.NewPrototype(store, nil)
	if *dbPath == "" {
		seedDemo(proto)
	}

	m, err := newModel(proto, *theme)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *smoke {
		m2, _ := m.step(values.KeyEvent{Key: "j", Text: "j"}, "j")
		m3, _ := m2.(model).step(values.KeyEvent{Key: "?", Text: "?"}, "?")
		fmt.Println(m3.(model).frame.String())
		fmt.Println(m3.(model).lastEvt)
		return
	}

	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
