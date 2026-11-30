package app

import (
	"errors"
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/form"
	"ofam.dev/ochazuke/widgets/modal"
)

func (a *App) refinerRun(s core.State, cmd core.Command) core.StepResult {
	if a.Store == nil {
		a.fail("refiner", errors.New("no store"))
		return core.Next(s)
	}
	projectID := a.defaultCaptureProjectID(s)
	refs, multi := a.targetRefs(s, cmd)
	refs = a.refinableKeyTarget(cmd, refs, multi)
	if projectID == "" && len(refs) > 0 {
		projectID = a.Store.RootTaskID(refs[0].ID)
	}
	if a.workFlag(agentcfg.RefinerPreviewPromptKey, agentcfg.DefaultRefinerPreviewPrompt) {
		return core.Next(a.previewRefinerPrompt(s, projectID, refs, multi))
	}
	if err := a.dispatchRefiner(projectID, refs); err != nil {
		a.fail("refiner", err)
	} else if multi {
		a.clearActiveVisual(s)
	}
	return core.Next(s)
}

// refinableKeyTarget drops a single key-targeted ref that cannot be refined.
func (a *App) refinableKeyTarget(cmd core.Command, refs []core.Ref, multi bool) []core.Ref {
	if multi || len(refs) == 0 || (cmd.Target != nil && !strings.HasPrefix(cmd.Source, "key:")) {
		return refs
	}
	record, _ := a.Store.Get(refs[0])
	if record == nil || !data.CanRefine(*record) || record.IsArchived() || data.IsIdea(*record) {
		return nil
	}
	return refs
}

func (a *App) composeRefiner(projectID string, refs []core.Ref) (agentcfg.ComposedDispatch, int, error) {
	body, count, err := a.Store.RefinerHandoff(projectID, refs)
	if err != nil {
		return agentcfg.ComposedDispatch{}, 0, err
	}
	profile := strings.TrimSpace(a.refinerAgentProfile())
	d, err := a.ComposeDispatch(a.refinerPromptSegment(), nil, body, agentcfg.PromptSelection{ProfileID: profile})
	if err == nil {
		d, err = agentcfg.CompleteRefinerDispatch(d, profile)
	}
	return d, count, err
}

func (a *App) dispatchRefiner(projectID string, refs []core.Ref) error {
	d, count, err := a.composeRefiner(projectID, refs)
	if err != nil {
		return err
	}
	return a.dispatchRefinerPrompt(projectID, d, count)
}

func (a *App) dispatchRefinerPrompt(projectID string, d agentcfg.ComposedDispatch, count int) error {
	entry, ok := a.resolveHarnessForLaunch(d.Profile.Harness)
	if !ok || entry.Shell {
		return fmt.Errorf("refiner: configure an agent harness for profile %q", d.Profile.ID)
	}
	req := dispatchTargetRequest{
		ProjectID: projectID,
		Defaults:  data.DispatchTargetSpec{Harness: entry.ID, Model: d.Profile.Model},
		BuildPrompt: func(data.DispatchTargetSpec, data.Record) (string, bool) {
			return d.Prompt, true
		},
	}
	spec := a.dispatchTargetDefaults(req)
	pane, delivered, err := a.resolveDispatchPane(req, spec)
	if err != nil {
		return err
	}
	if !delivered {
		a.deliverDispatchedPrompt(pane, d.Prompt)
	}
	a.say("sent %d raw items to the refiner", count)
	return nil
}

const refinerPromptScope = "refiner.prompt"

func (a *App) previewRefinerPrompt(s core.State, projectID string, refs []core.Ref, multi bool) core.State {
	dispatch, count, err := a.composeRefiner(projectID, refs)
	if err != nil {
		a.fail("refiner", err)
		return s
	}
	fm := form.New("", []core.ParamSpec{
		{Name: "prompt", Type: core.ParamString, Required: true},
	}, map[string]any{"prompt": dispatch.Prompt})
	fm.Wrap, fm.SubmitRow, fm.SubmitLabel = true, true, "Send prompt"
	return a.pushModal(s, modal.NewFormModal(fm, modal.FormOptions{
		ID: refinerPromptScope, Title: "Refiner prompt preview", WidthPct: 88, HeightPct: 86, DisableDrafts: true,
		RenderBody: func(fm *form.Model, focusID string) ui.ViewNode {
			return views.RefinerPromptBody(refinerPromptScope, dispatch.Profile.ID, dispatch.SegmentID, fm.View(focusID))
		},
		OnSubmit: func(map[string]any) modal.Result {
			// The form validates the prompt as required. Read its raw value to
			// preserve the whitespace in the composed or edited handoff.
			dispatch.Prompt, _ = fm.Values["prompt"].(string)
			if err := a.dispatchRefinerPrompt(projectID, dispatch, count); err != nil {
				a.fail("refiner", err)
				return modal.Result{}
			}
			if multi {
				a.afterModal(func(st core.State) core.State {
					a.clearActiveVisual(st)
					return st
				})
			}
			return modal.Result{Close: true, CloseReason: modal.CloseSubmit}
		},
	}))
}
