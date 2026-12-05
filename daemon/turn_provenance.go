package daemon

import (
	"cmp"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// Turn records.
//
// Every prompt a pane's agent receives becomes a data.KindTurn record: made
// running when the prompt arrives, patched with the response when the agent
// comes to rest (or marked needs_input when it waits on a person). The pane's
// telemetry keeps the id of its active turn, so records made while the turn
// runs (hook-indexed documents and context, MCP-created records) link to it
// through data.RelSpawnedBy.

// turnTitleMaxChars caps a turn's title.
const turnTitleMaxChars = 72

// activeTurn returns the id of paneID's active turn, "" when it has none.
func (ts *telemetryStore) activeTurn(paneID string) string {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if pt := ts.panes[paneID]; pt != nil {
		return pt.ActiveTurnID
	}
	return ""
}

// activeTurnPrompt returns paneID's active turn id and its prompt.
func (ts *telemetryStore) activeTurnPrompt(paneID string) (string, string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if pt := ts.panes[paneID]; pt != nil {
		return pt.ActiveTurnID, pt.ActiveTurnPrompt
	}
	return "", ""
}

// setActiveTurn records turnID (and its prompt) as paneID's active turn; an
// empty turnID clears it.
func (ts *telemetryStore) setActiveTurn(paneID, turnID, prompt string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	pt := ts.ensurePaneLocked(paneID)
	pt.ActiveTurnID, pt.ActiveTurnPrompt = turnID, prompt
}

// ActiveTurn returns the id of paneID's active turn, "" when it has none.
func (s *Server) ActiveTurn(paneID string) string {
	if s == nil || s.telemetry == nil {
		return ""
	}
	return s.telemetry.activeTurn(strings.TrimSpace(paneID))
}

// turnActor is the actor of the writes a hook event of ev's pane makes.
func turnActor(ev HookEvent) core.Actor {
	id := strings.TrimSpace(ev.PaneID)
	if id == "" {
		id = "hook"
	}
	return core.Actor{Kind: "agent", ID: id, Label: ev.Harness}
}

// beginTurn makes the turn record of ev's prompt and makes it the pane's
// active turn. A repeat of the active turn's prompt starts nothing; a
// running turn a new prompt replaces is marked interrupted.
func (s *Server) beginTurn(ev HookEvent) {
	paneID := strings.TrimSpace(ev.PaneID)
	prompt := sanitizeTurnText(ev.Prompt)
	if s.cfg.Store == nil || paneID == "" || ev.SubagentID != "" || prompt == "" {
		return
	}
	prevID, prevPrompt := s.telemetry.activeTurnPrompt(paneID)
	if prevID != "" && prevPrompt == prompt {
		return
	}
	actor := turnActor(ev)
	now := s.clock().UTC().Format(time.RFC3339)
	if prevID != "" {
		s.patchTurnIfRunning(prevID, map[string]any{"turnStatus": "interrupted", "endedAt": now}, "interrupt turn", actor)
	}

	paneRef := core.Ref{Kind: data.KindPane, ID: paneID}
	title := SummarizePromptTitle(prompt, turnTitleMaxChars)
	if title == "" {
		title = firstTitleLine(prompt)
	}
	fields := map[string]any{
		"title":      title,
		"prompt":     prompt,
		"turnStatus": "running",
		"sequence":   data.NextTurnSequence(s.cfg.Store, paneID),
		"pane":       paneRef,
		"startedAt":  now,
	}
	harness := strings.TrimSpace(ev.Harness)
	if pane, err := s.cfg.Store.Get(paneRef); err == nil {
		if t, ok := pane.RefField("task"); ok {
			fields["task"] = t
		}
		harness = cmp.Or(harness, pane.Text("harness"))
	}
	if lane, ok := s.claimedLane(paneRef); ok {
		fields["lane"] = lane
	}
	if harness != "" {
		fields["harness"] = harness
	}
	if sid := extractSessionID(ev.Payload); sid != "" {
		fields["sessionId"] = sid
	}
	if ev.Usage != nil && ev.Usage.Model != "" {
		fields["agentModel"] = ev.Usage.Model
	}
	rec, _, err := s.cfg.Store.Create(data.CreateInput{Kind: data.KindTurn, Fields: fields}, actor)
	if err != nil {
		s.telemetry.setActiveTurn(paneID, "", "")
		return
	}
	s.telemetry.setActiveTurn(paneID, rec.ID, prompt)
}

// endTurn closes or pauses the pane's active turn on a top-level done or
// needs-you state event.
func (s *Server) endTurn(ev HookEvent) {
	paneID := strings.TrimSpace(ev.PaneID)
	if s.cfg.Store == nil || paneID == "" || ev.SubagentID != "" || ev.Tool != "" {
		return
	}
	turnID := s.telemetry.activeTurn(paneID)
	if turnID == "" {
		return
	}
	actor := turnActor(ev)
	switch ev.State {
	case StateNeedsYou:
		s.patchTurnIfRunning(turnID, map[string]any{"turnStatus": "needs_input"}, "turn needs input", actor)
	case StateDone:
		fields := map[string]any{
			"turnStatus": "done",
			"endedAt":    s.clock().UTC().Format(time.RFC3339),
		}
		if resp := sanitizeTurnText(cmp.Or(ev.FinalResponse, ev.Response)); resp != "" {
			fields["response"] = resp
		}
		if sum := sanitizeTurnText(ev.Summary); sum != "" {
			fields["summary"] = sum
		}
		_, _, _ = s.cfg.Store.Patch(data.PatchInput{Ref: core.Ref{Kind: data.KindTurn, ID: turnID}, Fields: fields, Summary: "finish turn"}, actor)
		s.telemetry.setActiveTurn(paneID, "", "")
	}
}

// patchTurnIfRunning patches turnID when it is still running or waiting.
func (s *Server) patchTurnIfRunning(turnID string, fields map[string]any, summary string, actor core.Actor) {
	ref := core.Ref{Kind: data.KindTurn, ID: turnID}
	rec, err := s.cfg.Store.Get(ref)
	if err != nil {
		return
	}
	if st := rec.Text("turnStatus"); st != "" && st != "running" && st != "needs_input" {
		return
	}
	_, _, _ = s.cfg.Store.Patch(data.PatchInput{Ref: ref, Fields: fields, Summary: summary}, actor)
}

// claimedLane is the lane that claims paneRef, preferring a running one.
func (s *Server) claimedLane(paneRef core.Ref) (core.Ref, bool) {
	lanes, err := s.cfg.Store.RelatedRecords(paneRef, data.RelClaim, data.Incoming)
	if err != nil || len(lanes) == 0 {
		return core.Ref{}, false
	}
	best := -1
	for i, l := range lanes {
		if l.Kind != data.KindLane {
			continue
		}
		if best < 0 || (l.Text("laneStatus") == "running" && lanes[best].Text("laneStatus") != "running") {
			best = i
		}
	}
	if best < 0 {
		return core.Ref{}, false
	}
	return lanes[best].Ref(), true
}

// linkToActiveTurn links ref to paneID's active turn, if it has one.
func (s *Server) linkToActiveTurn(ref core.Ref, paneID string, actor core.Actor) {
	if s.cfg.Store == nil || paneID == "" {
		return
	}
	_ = data.LinkToTurn(s.cfg.Store, ref, s.telemetry.activeTurn(paneID), actor)
}
