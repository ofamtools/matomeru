package daemon

import (
	"time"

	"ofam.dev/matomeru/data"
)

// transcriptUsageDebounce is the least time between two reads of one pane's
// session transcript for usage.
const transcriptUsageDebounce = 5 * time.Second

// paneUsage holds the sources of one pane's usage: what its hooks report and
// count, and what its session transcript says.
type paneUsage struct {
	hook       data.UsageSnapshot // reported by hook payloads, plus the counts below
	prompts    int                // user prompts seen as hook events
	turns      int                // agent turns seen coming to rest
	transcript data.UsageSnapshot // last transcript read
	scanner    data.TranscriptUsage
	lastScan   time.Time
	scanning   bool
}

func (ts *telemetryStore) paneUsageLocked(paneID string) *paneUsage {
	pu := ts.usage[paneID]
	if pu == nil {
		pu = &paneUsage{}
		ts.usage[paneID] = pu
	}
	return pu
}

// ingestHookUsageLocked folds ev into the pane's usage: the typed snapshot
// its adapter extracted, one prompt per user prompt, and one turn each time
// the agent comes to rest (edge is that agent.done).
func (ts *telemetryStore) ingestHookUsageLocked(pt *PaneTelemetry, ev HookEvent, edge *AgentDoneEvent) {
	pu := ts.paneUsageLocked(pt.PaneID)
	if ev.SubagentID == "" {
		if ev.Prompt != "" {
			pu.prompts++
		}
		if edge != nil && edge.Event == EventAgentDone {
			pu.turns++
		}
	}
	counted := data.UsageSnapshot{PromptCount: pu.prompts, TurnCount: pu.turns}
	if ev.Usage != nil && ev.SubagentID == "" {
		pu.hook = pu.hook.Merge(*ev.Usage)
	}
	pu.hook = pu.hook.Merge(counted)
	ts.publishUsageLocked(pt, pu)
}

// publishUsageLocked sets pt.Usage to the transcript's usage overlaid with
// the hooks': a hook's figure is the newer one, and a count is the larger of
// the two (hook counts restart with the daemon, the transcript's do not).
func (ts *telemetryStore) publishUsageLocked(pt *PaneTelemetry, pu *paneUsage) {
	u := pu.transcript.Merge(pu.hook)
	if u == (data.UsageSnapshot{}) {
		pt.Usage = nil
		return
	}
	u.Harness = pt.Harness
	pt.Usage = &u
}

// refreshTranscriptUsage completes the pane's usage from its session
// transcript when its hooks send no context tokens. It runs only on a hook
// event, at most once per transcriptUsageDebounce per pane, reads only what
// was appended since the last read, and never writes the file. The file is
// read without ts.mu held.
func (ts *telemetryStore) refreshTranscriptUsage(paneID string, now time.Time) {
	if paneID == "" {
		return
	}
	ts.mu.Lock()
	pt := ts.panes[paneID]
	if pt == nil || pt.TranscriptPath == "" {
		ts.mu.Unlock()
		return
	}
	pu := ts.paneUsageLocked(paneID)
	hookHasContext := pu.hook.ContextTokens > 0 || pu.hook.ContextPctUsed > 0 || pu.hook.ContextPctLeft > 0
	debounced := !pu.lastScan.IsZero() && now.Sub(pu.lastScan) < transcriptUsageDebounce
	if hookHasContext || debounced || pu.scanning {
		ts.mu.Unlock()
		return
	}
	pu.scanning, pu.lastScan = true, now
	path := pt.TranscriptPath
	ts.mu.Unlock()

	// pu.scanner is touched only by the one scan pu.scanning admits.
	snap, ok := pu.scanner.Scan(path)

	ts.mu.Lock()
	defer ts.mu.Unlock()
	pu.scanning = false
	if !ok || ts.usage[paneID] != pu {
		return
	}
	pu.transcript = snap
	if pt = ts.panes[paneID]; pt != nil {
		ts.publishUsageLocked(pt, pu)
	}
}
