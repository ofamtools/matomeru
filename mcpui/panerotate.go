package mcpui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// Pane lifecycle tools: the deprecated state and one-shot rotation.
const (
	ToolPaneDeprecate   = "pane.deprecate"
	ToolPaneUndeprecate = "pane.undeprecate"
	ToolPaneRotate      = "pane.rotate"
)

// PaneStateArgs are the arguments of pane.deprecate and pane.undeprecate.
type PaneStateArgs struct {
	Pane string `json:"pane"`
	By   string `json:"by,omitempty"`
}

// PaneStateResult is returned by pane.deprecate and pane.undeprecate.
type PaneStateResult struct {
	Pane data.Record `json:"pane"`
}

// PaneRotateArgs are the arguments of pane.rotate.
type PaneRotateArgs struct {
	Pane string `json:"pane"`
	// Harness of the new pane; empty keeps the old pane's.
	Harness string `json:"harness,omitempty"`
	Title   string `json:"title,omitempty"`
	// Prompt is extra instruction appended to the continuation prompt.
	Prompt string `json:"prompt,omitempty"`
	// NoRefresh uses the handoff document as it stands instead of running
	// the summarizer first.
	NoRefresh bool        `json:"noRefresh,omitempty"`
	NoLaunch  bool        `json:"noLaunch,omitempty"`
	Cols      int         `json:"cols,omitempty"`
	Rows      int         `json:"rows,omitempty"`
	OnDone    *PaneOnDone `json:"onDone,omitempty"`
	By        string      `json:"by,omitempty"`
}

// PaneRotateResult is returned by pane.rotate.
type PaneRotateResult struct {
	OldPane   data.Record     `json:"oldPane"`
	NewPane   data.Record     `json:"newPane"`
	Handoff   HandoffResult   `json:"handoff"`
	Prompt    string          `json:"prompt"`
	Spawn     PaneSpawnResult `json:"spawn"`
	Continues *data.Relation  `json:"continues,omitempty"`
	Document  *data.Relation  `json:"handoffRelation,omitempty"`
}

func paneLifecycleToolSpecs() []ToolSpec {
	by := text("optional agent identifier recorded on the change set")
	return []ToolSpec{
		{
			Name:        ToolPaneDeprecate,
			Description: "Mark a pane deprecated: it stays listed and readable with a DEPRECATED badge, so its history is kept while new work goes to the pane that continues it. Not the same as archiving.",
			InputSchema: object([]string{"pane"}, props{"pane": text("pane ID"), "by": by}),
		},
		{
			Name:        ToolPaneUndeprecate,
			Description: "Clear a pane's deprecated state.",
			InputSchema: object([]string{"pane"}, props{"pane": text("pane ID"), "by": by}),
		},
		{
			Name:        ToolPaneHandoffRefresh,
			Description: "Bring a pane's rolling handoff document (pane --handoff--> document) up to date now: a cheap headless model (setting agent.handoffHarness) rewrites it from the previous handoff and the transcript added since. Returns {document, path, refreshed, summarized, notice}.",
			InputSchema: object([]string{"pane"}, props{"pane": text("pane ID"), "by": by}),
		},
		{
			Name:        ToolPaneRotate,
			Description: "Replace a long-running pane with a fresh one in one step: refresh its handoff document if stale, mark it deprecated, spawn a new pane (pane.spawn) that inherits its task, open lanes and cwd, relate newPane --continues--> oldPane and newPane --handoff--> document, and start the new session with a continuation prompt that names the handoff document path.",
			InputSchema: object([]string{"pane"}, props{
				"pane":      text("ID of the pane to rotate out"),
				"harness":   text("harness of the new pane; defaults to the old pane's"),
				"title":     text("title of the new pane; defaults to the old pane's"),
				"prompt":    text("extra instruction appended to the continuation prompt"),
				"noRefresh": flag("if true, use the handoff document as it stands instead of running the summarizer first"),
				"noLaunch":  flag("if true, create the new pane record and relations without starting a live PTY"),
				"cols":      count("initial terminal columns (default 120)"),
				"rows":      count("initial terminal rows (default 36)"),
				"onDone":    props{"type": "object", "description": "optional pane.spawn onDone callback for the new pane"},
				"by":        by,
			}),
		},
	}
}

func isPaneLifecycleTool(name string) bool {
	switch name {
	case ToolPaneDeprecate, ToolPaneUndeprecate, ToolPaneHandoffRefresh, ToolPaneRotate:
		return true
	}
	return false
}

func (p *PaneTools) callLifecycle(ctx context.Context, actor core.Actor, name string, raw json.RawMessage) (any, error) {
	switch name {
	case ToolPaneDeprecate, ToolPaneUndeprecate:
		var args PaneStateArgs
		if err := decodeArgs(raw, &args); err != nil {
			return nil, err
		}
		if name == ToolPaneDeprecate {
			return p.Deprecate(actor, args)
		}
		return p.Undeprecate(actor, args)
	case ToolPaneHandoffRefresh:
		var args PaneHandoffRefreshArgs
		if err := decodeArgs(raw, &args); err != nil {
			return nil, err
		}
		return p.HandoffRefresh(ctx, actor, args)
	case ToolPaneRotate:
		var args PaneRotateArgs
		if err := decodeArgs(raw, &args); err != nil {
			return nil, err
		}
		return p.Rotate(ctx, actor, args)
	}
	return nil, fmt.Errorf("unknown pane tool %q", name)
}

// Deprecate marks a pane deprecated.
func (p *PaneTools) Deprecate(actor core.Actor, args PaneStateArgs) (PaneStateResult, error) {
	return p.setPaneState(ToolPaneDeprecate, agentActor(actor, args.By), args.Pane, data.PaneStateDeprecated)
}

// Undeprecate clears a pane's deprecated state.
func (p *PaneTools) Undeprecate(actor core.Actor, args PaneStateArgs) (PaneStateResult, error) {
	return p.setPaneState(ToolPaneUndeprecate, agentActor(actor, args.By), args.Pane, "")
}

func (p *PaneTools) setPaneState(tool string, actor core.Actor, paneID, state string) (PaneStateResult, error) {
	paneID = strings.TrimSpace(paneID)
	if p.store == nil {
		return PaneStateResult{}, fmt.Errorf("%s: no store configured", tool)
	}
	if paneID == "" {
		return PaneStateResult{}, fmt.Errorf("%s: pane is required", tool)
	}
	rec, _, err := p.store.Patch(data.PatchInput{
		Ref:    core.Ref{Kind: data.KindPane, ID: paneID},
		Fields: map[string]any{data.FieldPaneState: state},
	}, actor)
	if err != nil {
		return PaneStateResult{}, fmt.Errorf("%s: %w", tool, err)
	}
	return PaneStateResult{Pane: *rec}, nil
}

// deprecatedNotice is the non-blocking warning shown when work is sent to a
// deprecated pane: the send still happens.
func (p *PaneTools) deprecatedNotice(paneID string) string {
	if p.store == nil {
		return ""
	}
	ref := core.Ref{Kind: data.KindPane, ID: paneID}
	pane, err := p.store.Get(ref)
	if err != nil || !data.IsPaneDeprecated(*pane) {
		return ""
	}
	notice := "pane " + paneID + " is deprecated"
	if rels, err := p.store.Related(ref, data.RelContinues, data.Incoming); err == nil && len(rels) > 0 {
		notice += "; pane " + rels[len(rels)-1].From.ID + " continues its work"
	}
	return notice
}

// Rotate replaces a pane with a fresh one that continues its work. It only
// composes the other pane verbs: handoff refresh, deprecate, spawn, relate.
func (p *PaneTools) Rotate(ctx context.Context, actor core.Actor, args PaneRotateArgs) (PaneRotateResult, error) {
	if p.store == nil || p.Handoffs == nil {
		return PaneRotateResult{}, errors.New("pane.rotate: no store configured")
	}
	oldID := strings.TrimSpace(args.Pane)
	if oldID == "" {
		return PaneRotateResult{}, errors.New("pane.rotate: pane is required")
	}
	act := agentActor(actor, args.By)
	old, err := p.store.Get(core.Ref{Kind: data.KindPane, ID: oldID})
	if err != nil {
		return PaneRotateResult{}, fmt.Errorf("pane.rotate: pane %q: %w", oldID, err)
	}
	res := PaneRotateResult{OldPane: *old}

	mode := HandoffIfStale
	if args.NoRefresh {
		mode = HandoffEnsure
	}
	res.Handoff, err = p.Handoffs.Refresh(ctx, act, oldID, mode)
	if err != nil {
		return res, fmt.Errorf("pane.rotate: %w", err)
	}

	wasDeprecated := data.IsPaneDeprecated(*old)
	dep, err := p.Deprecate(actor, PaneStateArgs{Pane: oldID, By: args.By})
	if err != nil {
		return res, fmt.Errorf("pane.rotate: %w", err)
	}
	res.OldPane = dep.Pane

	lanes := p.claimingLanes(old.Ref())
	spawn := PaneSpawnArgs{
		Title:    firstNonBlank(args.Title, old.Text("title")),
		Harness:  firstNonBlank(args.Harness, old.Text("harness")),
		Cwd:      old.Text("cwd"),
		Cols:     args.Cols,
		Rows:     args.Rows,
		NoLaunch: args.NoLaunch,
		OnDone:   args.OnDone,
		By:       args.By,
	}
	// A pane has no project field: its project is the root of its task
	// (Store.RootProjectID), so the task carries the project over.
	if task, ok := old.RefField("task"); ok {
		spawn.Task = task.ID
	}
	if len(lanes) > 0 {
		spawn.Lane = lanes[0].ID
	}
	res.Prompt = RotatePrompt(*old, res.Handoff.Path, args.Prompt)
	spawn.Prompt = res.Prompt

	res.Spawn, err = p.Spawn(ctx, actor, spawn)
	res.NewPane = res.Spawn.Pane
	if res.NewPane.ID == "" {
		// Nothing replaced the pane: leave it as it was.
		if !wasDeprecated {
			if back, uerr := p.Undeprecate(actor, PaneStateArgs{Pane: oldID, By: args.By}); uerr == nil {
				res.OldPane = back.Pane
			}
		}
		return res, fmt.Errorf("pane.rotate: %w", err)
	}
	spawnErr := err

	newRef := res.NewPane.Ref()
	for _, lane := range lanes[min(1, len(lanes)):] {
		_, _, _ = p.store.Relate(data.RelateInput{From: lane, Kind: data.RelClaim, To: newRef}, act)
	}
	if res.Continues, _, err = p.store.Relate(data.RelateInput{From: newRef, Kind: data.RelContinues, To: old.Ref()}, act); err != nil {
		return res, fmt.Errorf("pane.rotate: relate continues: %w", err)
	}
	if doc := res.Handoff.Document; doc != nil {
		if res.Document, _, err = p.store.Relate(data.RelateInput{From: newRef, Kind: data.RelHandoff, To: doc.Ref()}, act); err != nil {
			return res, fmt.Errorf("pane.rotate: relate handoff: %w", err)
		}
	}
	if spawnErr != nil {
		return res, fmt.Errorf("pane.rotate: %w", spawnErr)
	}
	return res, nil
}

// claimingLanes lists the open lanes that claim pane. A lane whose
// laneStatus ends its work (done, merged, cancelled: data.LaneProgressOf) stays
// with the old pane and is not carried to its successor.
func (p *PaneTools) claimingLanes(pane core.Ref) []core.Ref {
	rels, err := p.store.Related(pane, data.RelClaim, data.Incoming)
	if err != nil {
		return nil
	}
	var open []core.Ref
	for _, rel := range rels {
		if rel.From.Kind != data.KindLane {
			continue
		}
		lane, err := p.store.Get(rel.From)
		if err != nil || !data.LaneProgressOf(*lane).IsOpen() {
			continue
		}
		open = append(open, rel.From)
	}
	return open
}

// RotatePrompt is the first prompt of a pane that continues old: where the
// handoff document is and what to do with it.
func RotatePrompt(old data.Record, handoffPath, extra string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are continuing the work of pane %s", old.ID)
	if t := strings.TrimSpace(old.Text("title")); t != "" {
		fmt.Fprintf(&b, " (%q)", t)
	}
	b.WriteString(", which has been retired. ")
	fmt.Fprintf(&b, "Read its handoff document first: %s . ", handoffPath)
	b.WriteString("It holds the goal, the current state, the decisions made and the next steps. Then carry on from its next steps; ask only if the handoff leaves something undecided.")
	if extra = strings.TrimSpace(extra); extra != "" {
		b.WriteString("\n\n" + extra)
	}
	return b.String()
}
