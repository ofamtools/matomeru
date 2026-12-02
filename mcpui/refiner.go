package mcpui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

const (
	ToolRefinerRun          = "refiner.run"
	ToolRefinerPropose      = "refiner.propose"
	ToolRefinerApprove      = "refiner.approve"
	ToolRefinerApproveQueue = "refiner.approve_queue"
	ToolRefinerLeaveRaw     = "refiner.leave_raw"
	ToolRefinerDeny         = "refiner.deny"
)

func refinerToolSpecs() []ToolSpec {
	ids := func(desc string) props {
		return props{"type": "array", "items": props{"type": "string"}, "description": desc}
	}
	items := ids("Proposal task IDs")
	sources := ids("Raw task IDs")
	proposal := object([]string{"title"}, props{
		"title": text("New task title, at most 30 words"), "description": text("Full details"),
		"parent": text("Optional parent task ID"), "features": ids("Feature concept IDs"),
	})
	return []ToolSpec{
		{Name: ToolRefinerRun, Description: "Dispatch active raw work to the configured refiner", InputSchema: object(nil, props{"sources": sources, "project": text("Project task ID when sources are omitted")})},
		{Name: ToolRefinerPropose, Description: "Create refinement proposals linked to raw source tasks", InputSchema: object([]string{"sources", "items"}, props{
			"sources": sources, "items": props{"type": "array", "items": proposal},
		})},
		{Name: ToolRefinerApprove, Description: "Approve the given refinement proposals", InputSchema: object([]string{"items"}, props{"items": items})},
		{Name: ToolRefinerApproveQueue, Description: "Approve the given proposals and add them to a queue", InputSchema: object([]string{"items"}, props{"items": items, "queue": text("Queue name or ID")})},
		{Name: ToolRefinerLeaveRaw, Description: "Dismiss all open proposals for the given raw sources", InputSchema: object([]string{"sources"}, props{"sources": sources})},
		{Name: ToolRefinerDeny, Description: "Deny and archive the given proposals", InputSchema: object([]string{"items"}, props{"items": items})},
	}
}

func isRefinerTool(name string) bool {
	switch name {
	case ToolRefinerRun, ToolRefinerPropose, ToolRefinerApprove, ToolRefinerApproveQueue, ToolRefinerLeaveRaw, ToolRefinerDeny:
		return true
	}
	return false
}

type refinerTaskArgs struct {
	Sources []string `json:"sources"`
	Items   []string `json:"items"`
	Project string   `json:"project"`
	Queue   string   `json:"queue"`
}

type RefinerRunResult struct {
	Pane     PaneSpawnResult `json:"pane"`
	Count    int             `json:"count"`
	Warnings []string        `json:"warnings,omitempty"`
}

func (b *Toolbox) callRefinerOrUI(ctx context.Context, actor core.Actor, name string, raw json.RawMessage, getenv func(string) string) (any, error) {
	if isRefinerTool(name) {
		return b.callRefiner(ctx, actor, name, raw, getenv)
	}
	return b.Router.Call(ctx, actor, name, b.envDefaults(getenv, name, raw))
}

func (b *Toolbox) callRefiner(ctx context.Context, actor core.Actor, name string, raw json.RawMessage, getenv func(string) string) (any, error) {
	dir := agentcfg.ConfigDir(getenv)
	if b.Agents != nil && b.Agents.ConfigDir != "" {
		dir = b.Agents.ConfigDir
	}
	settings, err := agentcfg.LoadRefinerSettings(dir)
	if err != nil {
		return nil, fmt.Errorf("refiner settings: %w", err)
	}
	store := b.Data.store
	if name == ToolRefinerPropose {
		var req data.RefineProposalRequest
		if err := decodeArgs(raw, &req); err != nil {
			return nil, err
		}
		lineage, err := agentcfg.LoadLineageSettings(dir)
		if err != nil {
			return nil, fmt.Errorf("lineage settings: %w", err)
		}
		pane := cmp.Or(strings.TrimSpace(req.Pane), getenv(EnvPaneID))
		return data.ProposeRefinementWith(store, req.Input(), settings.AutoAccept, actor, lineage.Options(settings.FoldOriginals, pane))
	}
	var args refinerTaskArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	switch name {
	case ToolRefinerRun:
		project := strings.TrimSpace(args.Project)
		if project == "" {
			for _, id := range append(args.Sources, getenv(EnvTaskID)) {
				if id = strings.TrimSpace(id); id != "" {
					project = store.RootTaskID(id)
					break
				}
			}
		}
		return b.runRefiner(ctx, actor, dir, project, refinerTaskRefs(args.Sources), settings)
	case ToolRefinerApprove:
		return store.RefinerApprove(refinerTaskRefs(args.Items), settings.FoldOriginals, actor)
	case ToolRefinerApproveQueue:
		return store.RefinerApproveQueue(refinerTaskRefs(args.Items), args.Queue, settings.FoldOriginals, actor)
	case ToolRefinerLeaveRaw:
		return store.RefinerLeaveRawItems(refinerTaskRefs(args.Sources), actor)
	case ToolRefinerDeny:
		return store.RefinerDeny(refinerTaskRefs(args.Items), actor)
	}
	return nil, fmt.Errorf("unknown refiner tool %q", name)
}

func refinerTaskRefs(ids []string) []core.Ref {
	refs := make([]core.Ref, 0, len(ids))
	for _, id := range ids {
		refs = append(refs, core.Ref{Kind: data.KindTask, ID: strings.TrimSpace(id)})
	}
	return refs
}

func (b *Toolbox) runRefiner(ctx context.Context, actor core.Actor, dir, project string, refs []core.Ref, settings agentcfg.RefinerSettings) (RefinerRunResult, error) {
	if b.Panes == nil || b.Panes.Runtime == nil {
		return RefinerRunResult{}, errors.New("refiner: live daemon runtime not available")
	}
	body, count, err := b.Data.store.RefinerHandoff(project, refs)
	if err != nil {
		return RefinerRunResult{}, err
	}
	catalog, err := agentcfg.LoadAgentCatalogs(dir)
	if err != nil {
		return RefinerRunResult{}, err
	}
	dispatch, err := catalog.ComposeSelected(settings.PromptSegment, nil, body, agentcfg.PromptSelection{ProfileID: settings.AgentProfile})
	if err != nil {
		return RefinerRunResult{}, err
	}
	dispatch, err = agentcfg.CompleteRefinerDispatch(dispatch, settings.AgentProfile)
	if err != nil {
		return RefinerRunResult{}, err
	}
	warnings := dispatch.Warnings
	if model := strings.TrimSpace(dispatch.Profile.Model); model != "" {
		warnings = append(warnings, fmt.Sprintf("launching without model %s: pane.spawn does not select a model", model))
	}
	panes := *b.Panes
	panes.ConfigDir = cmp.Or(panes.ConfigDir, dir)
	pane, err := panes.Spawn(ctx, actor, PaneSpawnArgs{
		Title: "Refiner", Project: project, Harness: dispatch.Profile.Harness, Prompt: dispatch.Prompt,
	})
	return RefinerRunResult{Pane: pane, Count: count, Warnings: warnings}, err
}
