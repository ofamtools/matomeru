package app

import (
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/core"
)

const (
	cmdRefinerRun          = mcpui.ToolRefinerRun
	cmdRefinerApprove      = mcpui.ToolRefinerApprove
	cmdRefinerApproveQueue = mcpui.ToolRefinerApproveQueue
	cmdRefinerLeaveRaw     = mcpui.ToolRefinerLeaveRaw
	cmdRefinerDeny         = mcpui.ToolRefinerDeny
)

func refinerCommandSpecs() []core.CommandSpec {
	run := spec(cmdRefinerRun, "Refine selected raw work or raw work in the current project")
	run.Meta = map[string]any{"cli": "mtm refiner run [ID...] [--project ID]", "mcp": run.ID}
	settle := func(id, description, cli string) core.CommandSpec {
		cmd := recordSpec(id, description, []string{data.KindTask}, "", "editing")
		cmd.Meta["cli"] = "mtm refiner " + cli
		cmd.Meta["mcp"] = id
		return cmd
	}
	queue := settle(cmdRefinerApproveQueue, "Approve the selected proposals and add them to a queue", "approve-queue ID... [--queue NAME]")
	queue.Params = []core.ParamSpec{{Name: "queue", Type: core.ParamString, Description: "Queue name or ID (empty uses the default queue)"}}
	return []core.CommandSpec{
		run,
		settle(cmdRefinerApprove, "Approve the selected refinement proposals", "approve ID..."),
		queue,
		settle(cmdRefinerLeaveRaw, "Leave the selected sources raw and dismiss their open proposals", "leave-raw ID..."),
		settle(cmdRefinerDeny, "Deny and archive the selected refinement proposals", "deny ID..."),
	}
}

func (a *App) registerRefiner() {
	a.handle(cmdRefinerRun, a.refinerRun)
	a.handle(cmdRefinerApprove, a.settleRefiner("approved refinements", func(refs []core.Ref, _ core.Command) (*data.ChangeSet, error) {
		return a.Store.RefinerApprove(refs, a.refinerFoldOriginals(), User)
	}))
	a.handle(cmdRefinerApproveQueue, a.settleRefiner("approved and queued refinements", func(refs []core.Ref, cmd core.Command) (*data.ChangeSet, error) {
		return a.Store.RefinerApproveQueue(refs, cmd.Arg("queue"), a.refinerFoldOriginals(), User)
	}))
	a.handle(cmdRefinerLeaveRaw, a.settleRefiner("left sources raw", func(refs []core.Ref, _ core.Command) (*data.ChangeSet, error) {
		return a.Store.RefinerLeaveRawItems(refs, User)
	}))
	a.handle(cmdRefinerDeny, a.settleRefiner("denied refinements", func(refs []core.Ref, _ core.Command) (*data.ChangeSet, error) {
		return a.Store.RefinerDeny(refs, User)
	}))
}

func (a *App) settleRefiner(label string, settle func([]core.Ref, core.Command) (*data.ChangeSet, error)) func(core.State, core.Command) core.StepResult {
	return func(s core.State, cmd core.Command) core.StepResult {
		if a.Store == nil {
			a.fail(label, fmt.Errorf("refiner: no store"))
			return core.Next(s)
		}
		refs, multi := a.targetRefs(s, cmd)
		cs, err := settle(refs, cmd)
		if err == nil && multi {
			a.clearActiveVisual(s)
		}
		a.wrote(label, cs, err)
		return core.Next(s)
	}
}

func (a *App) setOutlineCaptureReadiness(fields map[string]any, kind, treeID, title string) {
	if _, supportsReadiness := a.schema(kind).Field(data.FieldReadiness); supportsReadiness && data.CaptureRawTask(title, a.isCleanSlateActive(kind, treeID)) {
		fields[data.FieldReadiness] = data.ReadinessRaw
	}
}
