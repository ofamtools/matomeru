package app

import (
	"fmt"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/modal"
)

// confirmThen runs run at once when the setting is off, and otherwise opens the
// shared confirmation modal (y/enter confirms, n/esc cancels, as for quit) and
// runs it only on confirm. Cancel changes nothing. The effects run returns
// (animation ticks) are handed to the modal result.
func (a *App) confirmThen(s core.State, setting string, opts modal.ConfirmOptions, run func() core.StepResult) core.StepResult {
	if !a.cfg.Settings.Bool(setting, true) {
		return run()
	}
	if opts.ConfirmLabel == "" {
		opts.ConfirmLabel = "Confirm"
	}
	opts.OnConfirm = func() modal.Result {
		return modal.Result{Effects: run().Effects}
	}
	return core.Next(a.openConfirm(s, opts))
}

// confirmArchive asks before a TUI archive (confirm.archive). An explicit
// programmatic target (a command carrying Target without a key: source, the
// same rule targetRefs uses) is a caller that decided already and does not ask.
func (a *App) confirmArchive(s core.State, c core.Command, refs []core.Ref, run func() core.StepResult) core.StepResult {
	if c.Target != nil && c.Target.ID != "" && !strings.HasPrefix(c.Source, "key:") {
		return run()
	}
	return a.confirmThen(s, SetConfirmArchive, a.archiveConfirmOptions(refs), run)
}

func (a *App) archiveConfirmOptions(refs []core.Ref) modal.ConfirmOptions {
	what := fmt.Sprintf("%d records", len(refs))
	if len(refs) == 1 {
		what = fmt.Sprintf("%q", a.title(refs[0]))
	}
	return modal.ConfirmOptions{
		Title:   "Archive",
		Message: fmt.Sprintf("Archive %s? You can undo it with u.", what),
	}
}
