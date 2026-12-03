package main

import (
	"bufio"
	"fmt"
	"os"
	"os/signal"
	"runtime/pprof"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Opt-in run profiling for the TUI, read from the environment so it costs
// nothing when unset:
//
//	MTM_CPUPROFILE=path  writes a Go CPU profile of the run to path, until the
//	                     program ends or receives SIGUSR1 (so a run that
//	                     cannot quit still leaves its profile).
//	MTM_FRAMELOG=path    appends one line per Update and View call:
//	                     "<unix-ms> <update|view> <msg type> <micros>".
//
// Both exist to measure lag on a real database (go tool pprof -top path).

// startCPUProfile starts the CPU profile named by MTM_CPUPROFILE and returns
// the function that stops it and closes the file.
func startCPUProfile() func() {
	path := os.Getenv("MTM_CPUPROFILE")
	if path == "" {
		return func() {}
	}
	f, err := os.Create(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mtm: MTM_CPUPROFILE: %v\n", err)
		return func() {}
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		fmt.Fprintf(os.Stderr, "mtm: MTM_CPUPROFILE: %v\n", err)
		_ = f.Close()
		return func() {}
	}
	var once sync.Once
	stop := func() {
		once.Do(func() {
			pprof.StopCPUProfile()
			_ = f.Close()
		})
	}
	usr1 := make(chan os.Signal, 1)
	signal.Notify(usr1, syscall.SIGUSR1)
	go func() {
		if _, ok := <-usr1; ok {
			stop()
		}
	}()
	return func() {
		signal.Stop(usr1)
		close(usr1)
		stop()
	}
}

// frameLog writes timed Update and View calls of a model to MTM_FRAMELOG.
type frameLog struct {
	mu sync.Mutex
	f  *os.File
	w  *bufio.Writer
	at time.Time // last flush
}

func (l *frameLog) record(kind string, msg tea.Msg, d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	name := "-"
	if msg != nil {
		name = fmt.Sprintf("%T", msg)
	}
	now := time.Now()
	fmt.Fprintf(l.w, "%d %s %s %d\n", now.UnixMilli(), kind, name, d.Microseconds())
	if now.Sub(l.at) > time.Second { // a killed run keeps all but the last second
		_ = l.w.Flush()
		l.at = now
	}
}

func (l *frameLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.w.Flush()
	_ = l.f.Close()
}

// timedModel wraps a model and records how long each Update and View takes.
type timedModel struct {
	inner tea.Model
	log   *frameLog
	last  tea.Msg
}

func (m *timedModel) Init() tea.Cmd { return m.inner.Init() }

func (m *timedModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	start := time.Now()
	next, cmd := m.inner.Update(msg)
	m.log.record("update", msg, time.Since(start))
	m.inner = next
	m.last = msg
	return m, cmd
}

func (m *timedModel) View() tea.View {
	start := time.Now()
	v := m.inner.View()
	m.log.record("view", m.last, time.Since(start))
	return v
}

// withFrameLog wraps model when MTM_FRAMELOG is set; the returned stop
// flushes the log.
func withFrameLog(model tea.Model) (tea.Model, func()) {
	path := os.Getenv("MTM_FRAMELOG")
	if path == "" {
		return model, func() {}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mtm: MTM_FRAMELOG: %v\n", err)
		return model, func() {}
	}
	l := &frameLog{f: f, w: bufio.NewWriter(f)}
	return &timedModel{inner: model, log: l}, l.close
}
