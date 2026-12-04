package app

import (
	"context"
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/core"
)

// CmdContextExtract runs the extraction rules over a target (the clipboard,
// a record, a file or directory) and stores what they find as context: the
// same call as `mtm context extract` and MCP context.extract.
const CmdContextExtract = "context.extract"

// registerContextHandlers registers the context verbs that run here.
func (a *App) registerContextHandlers() {
	a.handle(CmdContextPick, a.contextPick)
	a.handle(CmdContextExtract, a.contextExtract)
}

// contextExtract is context.extract. Its target is the target argument,
// else the focused record, else the clipboard; the results are related to
// that record and to the current project.
func (a *App) contextExtract(s core.State, c core.Command) core.StepResult {
	target := strings.TrimSpace(c.Arg("target"))
	if target == "" {
		target = mcpui.ExtractTargetClipboard
		if ref, ok := a.subject(s, c); ok {
			target = data.RefText(ref)
		}
	}
	task := refArgID(c, "task", data.KindTask)
	if task == "" {
		if proj, ok := a.currentProject(s, a.currentPaneID(s)); ok {
			task = proj.ID
		}
	}
	rs, rulesErr := a.contextRulesLoaded()
	tools := mcpui.NewContextTools(a.Store)
	tools.Rules = rs
	tools.Clipboard = func() (string, error) { return readClipboardText(activeClipboardEnv) }
	tools.CapturedText = a.capturedText
	res, err := tools.Extract(context.Background(), User, mcpui.ContextExtractArgs{
		Target: target, Pane: refArgID(c, "pane", data.KindPane), Task: task, DryRun: c.Arg("dryRun") == "true",
	})
	if err != nil {
		a.fail("context.extract", err)
		return core.Next(s)
	}
	if rulesErr != nil {
		a.warn("%v", rulesErr)
	}
	a.invalidateContextIndex()
	a.say("%s", contextExtractSummary(res))
	return core.Next(s)
}

// contextExtractSummary is the status line of a run: counts, then the
// first values found.
func contextExtractSummary(res *mcpui.ContextExtractResult) string {
	var vals []string
	for _, it := range res.Items {
		if len(vals) == 3 {
			vals = append(vals, "…")
			break
		}
		vals = append(vals, it.Kind+" "+clip(singleLineContextText(it.Value), 32))
	}
	msg := fmt.Sprintf("extracted %d from %s %s: %d new, %d related", res.Found, res.TargetKind, clip(res.Target, 40), res.Created, res.Related)
	if len(vals) > 0 {
		msg += " · " + strings.Join(vals, ", ")
	}
	return msg
}

// capturedText is a record's captured screen: the live frame of the pane
// with its id (records with no frame give none).
func (a *App) capturedText(_ context.Context, ref core.Ref) (string, bool) {
	frame, ok := a.rt.live.frames[ref.ID]
	if !ok || len(frame.Lines) == 0 {
		return "", false
	}
	return strings.Join(frame.Lines, "\n"), true
}
