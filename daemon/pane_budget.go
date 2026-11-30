package daemon

import (
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/harness"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

// paneBudgetConfigTTL is how long the daemon keeps the budget rules and
// harnesses.json it read before reading settings again.
const paneBudgetConfigTTL = 5 * time.Second

// paneBudgetWatch evaluates each pane's context budget (data.EvaluatePaneBudget,
// the same rules the app styles panes with) as its usage changes, and calls
// warn once each time a pane crosses from ok into warn or over. The zero
// value is ready; warn nil uses Server.NotePaneBudgetWarn.
type paneBudgetWatch struct {
	warn func(paneID string)

	mu        sync.Mutex
	panes     map[string]*paneBudgetState
	cfg       data.BudgetConfig
	harnesses harness.FileConfig
	loadedAt  time.Time
}

// paneBudgetState is one pane's last budget state and the harnesses.json
// entry it was launched with (read once from its pane record).
type paneBudgetState struct {
	state     string
	harnessID string
	model     string // the --model of that entry's command
	resolved  bool
}

// notePaneBudget evaluates paneID's budget from its telemetry usage and, on
// an ok -> warn (or ok -> over) edge, tells the handoff summarizer.
func (s *Server) notePaneBudget(paneID string) {
	if paneID == "" {
		return
	}
	tel, _ := s.telemetry.snapshot(paneID)
	pt := tel[paneID]
	if pt == nil || pt.Usage == nil {
		return
	}
	if !s.budget.crossed(s, paneID, *pt.Usage) {
		return
	}
	if s.budget.warn != nil {
		s.budget.warn(paneID)
		return
	}
	s.NotePaneBudgetWarn(paneID)
}

// crossed records paneID's budget state for snap and reports whether it just
// left ok for warn or over.
func (w *paneBudgetWatch) crossed(s *Server, paneID string, snap data.UsageSnapshot) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := s.clock()
	if w.loadedAt.IsZero() || now.Sub(w.loadedAt) >= paneBudgetConfigTTL {
		w.cfg = agentcfg.LoadBudgetConfig(s.cfg.ConfigDir)
		w.harnesses = harness.FileConfig{}
		if s.cfg.ConfigDir != "" {
			if loaded, err := harness.LoadFile(filepath.Join(s.cfg.ConfigDir, "harnesses.json")); err == nil {
				w.harnesses = loaded
			}
		}
		w.loadedAt = now
	}
	if w.panes == nil {
		w.panes = map[string]*paneBudgetState{}
	}
	st := w.panes[paneID]
	if st == nil {
		st = &paneBudgetState{}
		w.panes[paneID] = st
	}
	if !st.resolved && s.cfg.Store != nil {
		st.resolved = true
		if rec, err := s.cfg.Store.Get(core.Ref{Kind: data.KindPane, ID: paneID}); err == nil {
			st.harnessID = strings.TrimSpace(rec.Text("harness"))
			if entry, ok := harness.ResolveEntry(st.harnessID, w.harnesses); ok {
				st.model = harness.ModelFromCommand(entry.Command)
			}
		}
	}
	// The same completion the app gives a pane's usage (App.paneUsage).
	snap.HarnessID = st.harnessID
	if snap.Model == "" {
		snap.Model = st.model
	}
	state, _ := data.EvaluatePaneBudget(snap, w.cfg)
	prev := st.state
	st.state = state
	return prev != data.BudgetWarn && prev != data.BudgetOver && (state == data.BudgetWarn || state == data.BudgetOver)
}

// forget drops paneID's budget state when the pane closes.
func (w *paneBudgetWatch) forget(paneID string) {
	w.mu.Lock()
	delete(w.panes, paneID)
	w.mu.Unlock()
}
