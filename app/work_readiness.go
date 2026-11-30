package app

import (
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// CmdWorkReadinessCycle steps the selected tasks' readiness (refined -> raw ->
// idea -> refined), or sets it outright when given one. It is a record action,
// so ; on a task offers it without opening the edit form.
const CmdWorkReadinessCycle = "work.readiness.cycle"

func workReadinessCommandSpec() core.CommandSpec {
	cmd := recordSpec(CmdWorkReadinessCycle, "Step the selected tasks' readiness: refined, raw, idea (or set one with readiness)", []string{data.KindTask}, "", "editing")
	cmd.Params = append(workTaskParams(), core.ParamSpec{
		Name: "readiness", Type: core.ParamString, Enum: []string{data.ReadinessIdea, data.ReadinessRaw, data.ReadinessProposed, data.ReadinessRefined},
		Description: "readiness to set; omitted steps to the next of refined, raw, idea",
	})
	return cmd
}

func (a *App) registerWorkReadiness() {
	a.handle(CmdWorkReadinessCycle, func(s core.State, c core.Command) core.StepResult {
		refs, selected, err := a.workTaskTargets(s, c)
		if err != nil {
			a.fail("readiness", err)
			return core.Next(s)
		}
		if len(refs) == 0 {
			a.say("no work items selected")
			return core.Next(s)
		}
		cs, err := a.Store.SetTaskReadiness(refs, c.Arg("readiness"), User)
		what := "readiness"
		if err == nil && len(refs) == 1 {
			if rec, _ := a.Store.Get(refs[0]); rec != nil {
				what = "readiness " + data.Readiness(*rec) + " · " + strings.TrimSpace(rec.Text("title"))
			}
		}
		a.wrote(what, cs, err)
		if err == nil {
			a.invalidateQueueViews()
			if selected {
				a.clearActiveVisual(s)
			}
		}
		return core.Next(s)
	})
}
