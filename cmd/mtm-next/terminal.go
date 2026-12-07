package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "ofam.dev/matomeru/ext/bubbletea"
	"ofam.dev/matomeru/subsystems/terminal"
	"ofam.dev/matomeru/subsystems/values"
)

type terminalStartMsg struct{}

type terminalTickMsg struct{ id uint64 }

type terminalFrameMsg struct {
	generation uint64
	buffers    []values.TerminalBuffer
}

type terminalEffectMsg struct {
	effect values.Effect
	pane   values.Ref
	err    error
}

type terminalGeometryRetry struct {
	effect values.Effect
	after  time.Time
}

// terminalHost schedules daemon work from Update. Only one effect runs at a
// time so keystrokes, resizes, and attachment changes keep their order.
type terminalHost struct {
	ctx   context.Context
	spawn func(values.Args) (values.Ref, error)

	queue      []values.Effect
	running    bool
	geometry   int
	generation uint64
	retries    map[string]terminalGeometryRetry

	polling   bool
	tickDelay time.Duration
	tickID    uint64
	stopTick  context.CancelFunc
}

func (h *terminalHost) enqueue(effect values.Effect) {
	if changesTerminalGeometry(effect) {
		h.generation++
		h.geometry++
	}
	h.queue = append(h.queue, effect)
}

func changesTerminalGeometry(effect values.Effect) bool {
	switch effect.Kind {
	case "pty.attach", "pty.resize", "pty.detach":
		return true
	default:
		return false
	}
}

func (h *terminalHost) effectCmd() tea.Cmd {
	if h.running || len(h.queue) == 0 {
		return nil
	}
	effect := h.queue[0]
	h.queue[0] = values.Effect{}
	h.queue = h.queue[1:]
	h.running = true
	ctx, spawn := h.ctx, h.spawn
	return func() tea.Msg {
		result := terminalEffectMsg{effect: effect}
		if result.err = ctx.Err(); result.err != nil {
			return result
		}
		if effect.Kind == "pty.spawn" {
			if spawn == nil {
				result.err = errors.New("terminal launcher is unavailable")
			} else {
				result.pane, result.err = spawn(values.Args(effect.Payload))
			}
		} else {
			result.err = runTerminalEffect(effect)
		}
		return result
	}
}

func runTerminalEffect(effect values.Effect) error {
	term, ok := terminal.Get("")
	if !ok {
		return errors.New("terminal is unavailable")
	}
	size := values.Size{Width: effect.Width, Height: effect.Height}
	switch effect.Kind {
	case "pty.attach":
		_, err := term.Attach(effect.PaneID, size)
		return err
	case "pty.detach":
		err := term.Detach(effect.PaneID)
		if errors.Is(err, terminal.ErrNotAttached) {
			return nil
		}
		return err
	case "pty.resize":
		if !slices.Contains(term.Attached(), effect.PaneID) {
			_, err := term.Attach(effect.PaneID, size)
			return err
		}
		return term.Resize(effect.PaneID, size)
	case "pty.send":
		return term.SendKey(effect.PaneID, effect.Key)
	default:
		return fmt.Errorf("unknown terminal effect %q", effect.Kind)
	}
}

func (h *terminalHost) completeEffect(result terminalEffectMsg) {
	h.running = false
	effect := result.effect
	if !changesTerminalGeometry(effect) {
		return
	}
	h.geometry--
	if result.err == nil || effect.Kind == "pty.detach" {
		delete(h.retries, effect.PaneID)
		return
	}
	if h.retries == nil {
		h.retries = make(map[string]terminalGeometryRetry)
	}
	h.retries[effect.PaneID] = terminalGeometryRetry{effect: effect, after: time.Now().Add(time.Second)}
}

// retryGeometry lets a recovered pane catch up with its rendered size.
func (h *terminalHost) retryGeometry(buf values.TerminalBuffer, now time.Time) {
	retry, ok := h.retries[buf.PaneID()]
	if ok && buf.Running() && buf.Error() == "" && !now.Before(retry.after) {
		delete(h.retries, buf.PaneID())
		h.enqueue(retry.effect)
	}
}

func (h *terminalHost) cancelTick() {
	if h.stopTick != nil {
		h.stopTick()
		h.stopTick = nil
	}
}

// tickCmd maintains one lazy timer. A resize or remount invalidates any
// in-flight read without serializing typing behind a daemon snapshot.
func (h *terminalHost) tickCmd(screen values.Screen) tea.Cmd {
	if h.polling || h.geometry > 0 || len(screen.MountedResources()) == 0 {
		h.cancelTick()
		return nil
	}
	delay := 150 * time.Millisecond
	if screen.TerminalInputPane() != "" {
		delay = 40 * time.Millisecond
	}
	if h.stopTick != nil && delay == h.tickDelay {
		return nil
	}
	h.cancelTick()
	ctx, stop := context.WithCancel(h.ctx)
	h.stopTick, h.tickDelay = stop, delay
	h.tickID++
	id := h.tickID
	return func() tea.Msg {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			return terminalTickMsg{id: id}
		}
	}
}

func (h *terminalHost) readFrames(tick terminalTickMsg, screen values.Screen) tea.Cmd {
	if h.stopTick == nil || tick.id != h.tickID {
		return nil
	}
	h.cancelTick()
	h.polling = true
	panes := pollPanes(screen)
	ctx, generation := h.ctx, h.generation
	return func() tea.Msg {
		result := terminalFrameMsg{generation: generation}
		term, ok := terminal.Get("")
		if !ok {
			return result
		}
		for _, pane := range panes {
			if ctx.Err() != nil {
				break
			}
			result.buffers = append(result.buffers, term.Frame(pane))
		}
		return result
	}
}

func pollPanes(screen values.Screen) []string {
	mounts := screen.MountedResources()
	panes := make([]string, 0, len(mounts))
	seen := make(map[string]bool, len(mounts))
	for _, mount := range mounts {
		if !seen[mount.PaneID] {
			seen[mount.PaneID] = true
			panes = append(panes, mount.PaneID)
		}
	}
	if input := slices.Index(panes, screen.TerminalInputPane()); input > 0 {
		panes[0], panes[input] = panes[input], panes[0]
	}
	return panes
}

func (m model) finishTerminalEffect(msg terminalEffectMsg) (tea.Model, tea.Cmd) {
	m.terminal.completeEffect(msg)
	if msg.effect.Kind == "pty.spawn" {
		detail := ""
		if msg.err != nil {
			detail = msg.err.Error()
		}
		return m.step(values.NewTerminalSpawnEvent(msg.pane, detail), msg.effect.Kind)
	}
	if msg.err != nil {
		m.lastEvt = statusHelp(m.dbMode, msg.effect.Kind, m.screen, []string{msg.err.Error()})
	}
	return m.withCommands(nil)
}

func (m model) receiveTerminalFrames(msg terminalFrameMsg) (tea.Model, tea.Cmd) {
	m.terminal.polling = false
	var cmds []tea.Cmd
	if msg.generation != m.terminal.generation {
		return m.withCommands(cmds)
	}
	now := time.Now()
	for _, buf := range msg.buffers {
		m.terminal.retryGeometry(buf, now)
		prior, ok := m.screen.TerminalBuffer(buf.PaneID())
		if !ok || !prior.SameFrame(buf) {
			var quit bool
			cmds, quit = m.applyEvent(values.NewTerminalFrameEvent(buf), "", cmds)
			if quit {
				m.terminal.cancelTick()
				return m, tea.Quit
			}
		}
	}
	return m.withCommands(cmds)
}

type terminalSpawner struct {
	db       string
	launcher *terminal.PaneLauncher
	creator  values.RecordCreator
}

func (s terminalSpawner) Spawn(args values.Args) (values.Ref, error) {
	cwd := strings.TrimSpace(args.String("cwd", ""))
	if cwd == "" {
		cwd = "."
	}
	cwd, err := filepath.Abs(cwd)
	if err != nil {
		return values.Ref{}, err
	}
	harness := strings.TrimSpace(args.String("harness", ""))
	title := strings.TrimSpace(args.String("title", ""))
	if title == "" {
		title = harness
		if title == "" {
			title = filepath.Base(os.Getenv("SHELL"))
			if title == "." {
				title = "Terminal"
			}
		}
	}
	pane, err := s.creator.Create("pane", values.Map{"title": title, "harness": harness, "cwd": cwd})
	if err != nil {
		return values.Ref{}, err
	}
	spec := terminal.PaneLaunch{
		ID: pane.Ref().ID, Harness: harness, Cwd: cwd, Prompt: args.String("prompt", ""),
		Env: map[string]string{"MTM_DB": s.db},
	}
	if err := s.launcher.Launch(spec); err != nil {
		_, patchErr := pane.Patch(values.Map{"runStatus": "dead", "error": err.Error()})
		return pane.Ref(), errors.Join(err, patchErr)
	}
	_, err = pane.Set("runStatus", "running")
	return pane.Ref(), err
}
