package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/modal"
)

const (
	refinerApproveKey = "alt+a"
	refinerQueueKey   = "alt+q"
	refinerDenyKey    = "alt+d"
	refinerRawKey     = "alt+l"
	refinerReviewKey  = "alt+r"
	refinerRunKey     = "R"
)

func refinerBindings() []core.Binding {
	var out []core.Binding
	for _, mode := range []string{ModeNormal, ModeOutline} {
		// The readiness fact, not the summary mark: a queued, running or done
		// proposal carries another mark and must keep its settle keys.
		proposal := `facts.readiness == "proposed" && facts.archiveStatus == "active"`
		raw := "facts.hasOpenProposals"
		out = append(out,
			when(bind(mode, data.KindTask, refinerApproveKey, cmdRefinerApprove, "approve proposal"), proposal),
			when(bind(mode, data.KindTask, refinerQueueKey, cmdRefinerApproveQueue, "approve & queue proposal"), proposal),
			when(bind(mode, data.KindTask, refinerDenyKey, cmdRefinerDeny, "deny proposal"), proposal),
			when(bind(mode, data.KindTask, refinerRawKey, cmdRefinerLeaveRaw, "leave source raw"), raw),
			when(bind(mode, data.KindTask, refinerReviewKey, cmdRefinerReview, "review refinements"), proposal+" || "+raw),
		)
	}
	// The Work section and outline mode hint R in their footers. The task row
	// carries no hint of its own, so a task table's footer keeps its keys.
	out = append(out,
		hidden(when(bind(ModeNormal, data.KindTask, refinerRunKey, cmdRefinerRun, "refine raw work"), whenWorkRecordRow)),
		when(bind(ModeNormal, views.ScopeProjectContent, refinerRunKey, cmdRefinerRun, "refine raw work"), whenWorkSection+" && !facts.workExtra"),
		when(bind(ModeOutline, "", refinerRunKey, cmdRefinerRun, "refine raw work"), whenWorkRecordRow),
	)
	return append(out, refinerModalBindings()...)
}

const (
	cmdRefinerRun          = mcpui.ToolRefinerRun
	cmdRefinerApprove      = mcpui.ToolRefinerApprove
	cmdRefinerApproveQueue = mcpui.ToolRefinerApproveQueue
	cmdRefinerLeaveRaw     = mcpui.ToolRefinerLeaveRaw
	cmdRefinerDeny         = mcpui.ToolRefinerDeny
	cmdRefinerReview       = "refiner.review"
)

func refinerCommandSpecs() []core.CommandSpec {
	// run and review are record actions too, so ; on a task offers them; the
	// palette, CLI and MCP reach them exactly as before.
	run := recordSpec(cmdRefinerRun, "Refine selected raw work or raw work in the current project", []string{data.KindTask}, "")
	run.Meta["cli"], run.Meta["mcp"] = "mtm refiner run [ID...] [--project ID]", run.ID
	settle := func(id, description, cli string) core.CommandSpec {
		cmd := recordSpec(id, description, []string{data.KindTask}, "", "editing")
		cmd.Meta["cli"] = "mtm refiner " + cli
		cmd.Meta["mcp"] = id
		return cmd
	}
	queue := settle(cmdRefinerApproveQueue, "Approve the selected proposals and add them to a queue", "approve-queue ID... [--queue NAME]")
	queue.Params = []core.ParamSpec{{Name: "queue", Type: core.ParamString, Description: "Queue name or ID (leave empty to pick a queue)"}}
	move := core.CommandSpec{ID: cmdRefinerReviewMove, Description: "Move between refinement proposals", Meta: map[string]any{"internal": true}}
	commit := core.CommandSpec{ID: cmdRefinerReviewCommit, Description: "Apply pending refinement edits", Meta: map[string]any{"internal": true, "actionLog": false}}
	return []core.CommandSpec{
		run,
		recordSpec(cmdRefinerReview, "Review and edit open refinement proposals", []string{data.KindTask}, ""),
		move, commit,
		settle(cmdRefinerApprove, "Approve the selected refinement proposals", "approve ID..."),
		queue,
		settle(cmdRefinerLeaveRaw, "Leave the selected sources raw and dismiss their open proposals", "leave-raw ID..."),
		settle(cmdRefinerDeny, "Deny and archive the selected refinement proposals", "deny ID..."),
	}
}

func (a *App) registerRefiner() {
	a.handle(cmdRefinerRun, a.refinerRun)
	a.handle(cmdRefinerReview, a.openRefinerReview)
	a.handle(cmdRefinerReviewMove, a.handleModal)
	a.handle(cmdRefinerReviewCommit, a.commitRefinerReviewEffect)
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
		review, _ := a.modals.Top().(*refinerReviewModal)
		if len(cmd.Targets) > 0 {
			refs, multi = cmd.Targets, cmd.Args["visual"] == true
		} else if review != nil && cmd.Target == nil {
			if !review.commitEdits() {
				return core.Next(s)
			}
			refs, multi = review.publishRefs(cmd.ID), review.multi
		}
		if cmd.ID == cmdRefinerApproveQueue && strings.TrimSpace(cmd.Arg("queue")) == "" {
			return core.Next(a.pickRefinerQueue(s, refs, multi))
		}
		cs, err := settle(refs, cmd)
		if err == nil {
			s = a.finishRefinerSettlement(s, review, multi, cmd)
		}
		a.wrote(label, cs, err)
		return core.Next(s)
	}
}

func (a *App) finishRefinerSettlement(s core.State, review *refinerReviewModal, multi bool, cmd core.Command) core.State {
	if review != nil && cmd.Target == nil {
		s = a.popModal(s, modal.CloseSubmit)
	}
	if multi {
		a.clearActiveVisual(s)
	}
	return s
}
