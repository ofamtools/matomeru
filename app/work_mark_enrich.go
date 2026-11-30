package app

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"weak"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

type workMarkLaneSnapshot struct {
	rev    int64
	states map[string][]data.LaneState
}

// The existing tree hook accepts only the note-thread map. Cache the batch by
// store revision here so every outline shares it without adding queries per
// row. Weak keys keep this cache from retaining closed stores; expired entries
// are removed on the next miss.
var workMarkLanes = struct {
	sync.Mutex
	stores map[weak.Pointer[data.Store]]workMarkLaneSnapshot
}{stores: map[weak.Pointer[data.Store]]workMarkLaneSnapshot{}}

func (a *App) workMarkLaneStates() map[string][]data.LaneState {
	if a == nil || a.Store == nil {
		return nil
	}
	rev := a.storeRev()
	key := weak.Make(a.Store)
	workMarkLanes.Lock()
	defer workMarkLanes.Unlock()
	if cached, ok := workMarkLanes.stores[key]; ok && cached.rev == rev {
		return cached.states
	}
	for old := range workMarkLanes.stores {
		if old.Value() == nil {
			delete(workMarkLanes.stores, old)
		}
	}
	// Failed reads also occupy this revision: an unavailable store must not
	// cause one failed batch query per row. The next revision retries it.
	states, _ := data.TaskLaneStatesFor(a.Store, nil)
	workMarkLanes.stores[key] = workMarkLaneSnapshot{rev: rev, states: states}
	return states
}

func workMarkInput(rec data.Record, lanes []data.LaneState) data.WorkMarkInput {
	statuses := make([]string, len(lanes))
	for i, lane := range lanes {
		statuses[i] = lane.Status
	}
	_, hasQueue := rec.RefField(data.FieldQueue)
	queueName := strings.TrimSpace(rec.Text(data.FieldQueueName))
	agentStatus := rec.Text("agentStatus")
	open := !slices.Contains([]string{"done", "cancelled"}, rec.Text("workStatus"))
	return data.WorkMarkInput{
		Readiness: data.Readiness(rec), WorkStatus: rec.Text("workStatus"), OwnerReviewed: data.IsOwnerReviewed(rec),
		NeedsYou:   rec.Text("agentStatus") == data.AgentStatusNeedsYou,
		LaneStates: statuses,
		Queued: rec.Text("agentStatus") == data.AgentStatusQueued || hasQueue ||
			(queueName != "" && data.NormalizeQueueName(queueName) != data.DefaultQueueName),
		// agentDispatchedAt is a historical stamp; it only means "sent" while the
		// task is still waiting for the agent to pick it up.
		Dispatched: open && agentStatus == data.AgentStatusQueued &&
			strings.TrimSpace(rec.Text("agentDispatchedAt")) != "" && !slices.Contains(statuses, "running"),
		AgentWorking: open && agentStatus == data.AgentStatusWorking,
	}
}

// applyWorkMark enriches the pure node after schema and note gutter rules.
// Facts remain truthful even when either visual indicator is disabled.
func (a *App) applyWorkMark(rec data.Record, nd *tree.Node, lanes map[string][]data.LaneState) {
	if nd == nil {
		return
	}
	mark := data.DeriveWorkMark(workMarkInput(rec, lanes[rec.ID]))
	if nd.Facts == nil {
		nd.Facts = map[string]any{}
	}
	nd.Facts["workMark"] = mark.Key
	nd.Facts["workMarkLabel"] = mark.Label
	nd.Facts["workMarkUnreviewed"] = mark.Unreviewed
	nd.Facts["workUnreviewedDoneDot"] = a.workUnreviewedDoneDot()
	nd.Facts["workMarkBadge"] = a.workMarkBadgeEnabled()
	a.applyRefinerSourceFact(rec, nd)
	if a.workMarkGutterEnabled() && a.outlineGutterEnabled() {
		nd.Gutter, nd.GutterTone = mark.Glyph, mark.Tone
		// The status icon already draws this glyph; a second copy in the
		// gutter reads as noise ("○ ▾ ○ title"). The gutter column stays, so
		// titles keep their alignment.
		if nd.Icon == mark.Glyph && a.workMarkGutterDedupe() {
			nd.Gutter, nd.GutterTone = "", ""
		}
	}
	for _, rule := range data.WorkMarkBadgeRules() {
		if show, err := views.EvalExpr(rule.When, nd.Facts); err == nil && show {
			nd.Badges = append(nd.Badges, ui.Badge{Text: rule.Text, Tone: rule.Tone})
		}
	}
}

func withWorkMarkTheme(theme ui.Theme) ui.Theme {
	theme.Tones = maps.Clone(theme.Tones)
	if theme.Tones == nil {
		theme.Tones = map[string]ui.ToneStyle{}
	}
	for token, color := range data.DefaultWorkMarkTheme() {
		theme.Tones[token] = ui.ToneStyle{Fg: color}
	}
	return theme
}
