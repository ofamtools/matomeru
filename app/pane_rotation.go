package app

import (
	"context"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/matomeru/ptyhost"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
)

// harnessKind is the harness noun (data/nouns/harness.json), the kind
// pane.rotate's harness argument refers to.
const harnessKind = "harness"

// Pane lifecycle from the palette: the deprecated state, the rolling handoff
// document and one-shot rotation. The handlers only pick the pane and report;
// the verbs themselves are mcpui.PaneTools', the same ones the CLI and the
// MCP gateway run.
const (
	CmdPaneDeprecate      = mcpui.ToolPaneDeprecate
	CmdPaneUndeprecate    = mcpui.ToolPaneUndeprecate
	CmdPaneHandoffRefresh = mcpui.ToolPaneHandoffRefresh
	CmdPaneRotate         = mcpui.ToolPaneRotate
)

func paneRotationCommandSpecs() []core.CommandSpec {
	pane := core.ParamSpec{Name: "pane", Type: core.ParamRef, RefKinds: []string{data.KindPane}, Description: "optional pane (record, ID or title; defaults to focused or active pane)"}
	meta := map[string]any{"record": true, "kinds": []string{data.KindPane}}
	return []core.CommandSpec{
		{ID: CmdPaneDeprecate, Description: "Mark the pane deprecated: still listed and readable, replaced by the pane that continues it", Params: []core.ParamSpec{pane}, Meta: meta},
		{ID: CmdPaneUndeprecate, Description: "Clear the pane's deprecated state", Params: []core.ParamSpec{pane}, Meta: meta},
		{ID: CmdPaneHandoffRefresh, Description: "Bring the pane's rolling handoff document up to date now (cheap background model)", Params: []core.ParamSpec{pane}, Meta: meta},
		{
			ID:          CmdPaneRotate,
			Description: "Rotate the pane: refresh its handoff, deprecate it and start a fresh pane that continues from the handoff document",
			Params: []core.ParamSpec{pane,
				{Name: "harness", Type: core.ParamRef, RefKinds: []string{harnessKind}, Description: "harness of the new pane (record or ID; defaults to the old pane's)"}},
			Meta: meta,
		},
	}
}

func (a *App) registerPaneRotation() {
	a.handle(CmdPaneDeprecate, a.paneSetDeprecated(true))
	a.handle(CmdPaneUndeprecate, a.paneSetDeprecated(false))
	a.handle(CmdPaneHandoffRefresh, a.paneHandoffRefresh)
	a.handle(CmdPaneRotate, a.paneRotate)
}

// paneLifecycleTools returns the PaneTools the palette verbs run: over the
// app's store, its PTY host and the same summarizer the daemon uses.
func (a *App) paneLifecycleTools() *mcpui.PaneTools {
	if a.panes.lifecycle != nil {
		a.panes.lifecycle.Runtime = a.hostPaneRuntime()
		return a.panes.lifecycle
	}
	tools := mcpui.NewPaneTools(a.Store)
	tools.Runtime = a.hostPaneRuntime()
	tools.MCPURL = a.paneMCPURL
	tools.Deliver = daemon.PromptDelivery(a.opts.ConfigDir)
	tools.ResolveLaunchWithPrompt = func(harnessID, mcpURL, paneID, customCmd, prompt string) (mcpui.PaneLaunchSpec, error) {
		cmd, env, delivered, err := daemon.ResolveHarnessLaunchWithPrompt(a.opts.ConfigDir, harnessID, mcpURL, paneID, customCmd, prompt)
		return mcpui.PaneLaunchSpec{Cmd: cmd, Env: env, PromptDeliveredInCmd: delivered}, err
	}
	if tools.Handoffs != nil {
		tools.Handoffs.ConfigDir = a.opts.ConfigDir
		tools.Handoffs.Runner = daemon.NewHarnessHandoffRunner(a.opts.ConfigDir)
		tools.Handoffs.Clock = a.now
	}
	a.panes.lifecycle = tools
	return tools
}

func (a *App) paneSetDeprecated(deprecated bool) func(core.State, core.Command) core.StepResult {
	return func(s core.State, c core.Command) core.StepResult {
		pane, ok := a.resolvePinTargetPane(s, c)
		if !ok {
			a.say("no pane selected")
			return core.Next(s)
		}
		tools, args := a.paneLifecycleTools(), mcpui.PaneStateArgs{Pane: pane.ID}
		title := views.Title(a.schema(data.KindPane), *pane)
		var err error
		if deprecated {
			_, err = tools.Deprecate(User, args)
		} else {
			_, err = tools.Undeprecate(User, args)
		}
		switch {
		case err != nil:
			a.fail("pane state", err)
		case deprecated:
			a.say("deprecated %s · still readable, send new work to its successor", title)
		default:
			a.say("%s is no longer deprecated", title)
		}
		a.paneLifecycleChanged()
		return core.Next(s)
	}
}

func (a *App) paneLifecycleChanged() {
	a.panes.railCacheKey = ""
	a.viewMemo.gen++
}

// paneHandoffRefresh runs the summarizer off the UI goroutine and reports
// when the document is written.
func (a *App) paneHandoffRefresh(s core.State, c core.Command) core.StepResult {
	pane, ok := a.resolvePinTargetPane(s, c)
	if !ok {
		a.say("no pane selected")
		return core.Next(s)
	}
	tools, id := a.paneLifecycleTools(), pane.ID
	a.say("refreshing the handoff of %s…", views.Title(a.schema(data.KindPane), *pane))
	a.background(func(ctx context.Context) func(core.State) core.State {
		res, err := tools.Handoffs.Refresh(ctx, User, id, mcpui.HandoffIfStale)
		return func(s core.State) core.State {
			a.reportHandoff(res, err)
			return s
		}
	})
	return core.Next(s)
}

func (a *App) reportHandoff(res mcpui.HandoffResult, err error) {
	switch {
	case err != nil:
		a.fail("handoff", err)
	case res.Notice != "":
		a.say("handoff %s · %s", res.Path, res.Notice)
	case res.Refreshed:
		a.say("handoff written: %s", res.Path)
	default:
		a.say("handoff is current: %s", res.Path)
	}
	a.paneLifecycleChanged()
}

// paneRotate refreshes the handoff in the background (the slow part), then
// deprecates the pane and starts its successor on the UI goroutine.
func (a *App) paneRotate(s core.State, c core.Command) core.StepResult {
	pane, ok := a.resolvePinTargetPane(s, c)
	if !ok {
		a.say("no pane selected to rotate")
		return core.Next(s)
	}
	tools := a.paneLifecycleTools()
	args := mcpui.PaneRotateArgs{
		Pane:      pane.ID,
		Harness:   refArgID(c, "harness", harnessKind),
		NoRefresh: true, // refreshed below, off the UI goroutine
		NoLaunch:  tools.Runtime == nil,
	}
	args.Cols, args.Rows = a.screenSize()
	a.say("rotating %s · writing its handoff…", views.Title(a.schema(data.KindPane), *pane))
	a.background(func(ctx context.Context) func(core.State) core.State {
		_, refreshErr := tools.Handoffs.Refresh(ctx, User, args.Pane, mcpui.HandoffIfStale)
		return func(s core.State) core.State {
			if refreshErr != nil {
				a.fail("rotate pane", refreshErr)
				return s
			}
			res, err := a.paneLifecycleTools().Rotate(ctx, User, args)
			if err != nil {
				a.fail("rotate pane", err)
			} else {
				a.say("rotated into %s · handoff %s", views.Title(a.schema(data.KindPane), res.NewPane), res.Handoff.Path)
			}
			a.paneLifecycleChanged()
			return s
		}
	})
	return core.Next(s)
}

// hostPaneRuntime adapts the app's PTY host to the runtime PaneTools spawns
// into, so a rotated pane opens in the same host as every other pane. It is
// nil without a host.
func (a *App) hostPaneRuntime() mcpui.PaneRuntime {
	if a.panes.Host == nil {
		return nil
	}
	return hostPaneRuntime{host: a.panes.Host}
}

type hostPaneRuntime struct{ host ptyhost.Host }

func (r hostPaneRuntime) Open(_ context.Context, req mcpui.PaneOpenRequest) error {
	if host, ok := r.host.(ptyhost.EnvOpener); ok {
		return host.OpenWithEnv(req.ID, req.Cmd, req.Cwd, req.Cols, req.Rows, req.Env)
	}
	return r.host.Open(req.ID, req.Cmd, req.Cwd, req.Cols, req.Rows)
}

func (r hostPaneRuntime) Write(_ context.Context, paneID string, b []byte) error {
	return r.host.Write(paneID, b)
}

func (r hostPaneRuntime) Snapshot(_ context.Context, paneID string) (mcpui.PaneSnapshot, bool, error) {
	f, ok := r.host.Snapshot(paneID)
	if !ok {
		return mcpui.PaneSnapshot{}, false, nil
	}
	return mcpui.PaneSnapshot{Plain: f.Plain, Cols: f.Cols, Rows: f.Rows, Exited: f.Exited, ExitCode: f.ExitCode}, true, nil
}

func (r hostPaneRuntime) Status(ctx context.Context, paneID string) (mcpui.PaneLiveStatus, error) {
	snap, ok, _ := r.Snapshot(ctx, paneID)
	return mcpui.PaneLiveStatus{Live: ok, Exited: snap.Exited, ExitCode: snap.ExitCode, Cols: snap.Cols, Rows: snap.Rows}, nil
}

func (r hostPaneRuntime) Close(_ context.Context, paneID string) error {
	return r.host.Close(paneID)
}
