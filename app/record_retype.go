package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// CmdRecordRetype changes a record's type (kind): data.Store.Retype. Its
// kind parameter is asked for with the noun kinds as choices when a key
// runs it without one.
const CmdRecordRetype = "record.retype"

func (a *App) registerRecordRetype() {
	a.handle(CmdRecordRetype, a.recordRetype)
}

// recordRetype retypes the ref argument, or the selection, or the focused
// record, each in its own change set, and follows a retyped record the
// Show page was showing to its new identity.
func (a *App) recordRetype(s core.State, c core.Command) core.StepResult {
	kind := strings.TrimSpace(c.Arg("kind"))
	refs, fromSel := a.retypeTargets(s, c)
	if len(refs) == 0 {
		a.say("nothing here to retype")
		return core.Next(s)
	}
	if fromSel {
		a.clearActiveVisual(s)
	}
	shown, showing := a.activeShowRef(s)
	changed, last := 0, core.Ref{}
	var firstErr error
	for _, ref := range refs {
		res, cs, err := a.Store.Retype(ref, kind, User)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if cs != nil {
			changed++
			last = res.To
		}
		if showing && shown == ref && cs != nil {
			s = a.show(s, res.To)
		}
	}
	switch {
	case changed == 0 && firstErr != nil:
		a.fail("retype", firstErr)
	case changed == 0:
		a.say("retype: already a %s", kind)
	case changed == 1:
		a.say("retyped to %s · u undoes", data.RefText(last))
	default:
		a.say("retyped %d records to %s · u undoes the last", changed, kind)
	}
	return core.Next(s)
}

// retypeTargets resolves the records record.retype acts on: its ref
// argument ({kind, id} or "kind:id"), or the selection, or the focused record.
func (a *App) retypeTargets(s core.State, c core.Command) ([]core.Ref, bool) {
	if ref, ok := data.AsRef(c.Args["ref"]); ok {
		return []core.Ref{ref}, false
	}
	if k, id, ok := strings.Cut(strings.TrimSpace(fmt.Sprint(c.Args["ref"])), ":"); ok && k != "" && id != "" {
		return []core.Ref{{Kind: k, ID: id}}, false
	}
	return a.targetRefs(s, c)
}
