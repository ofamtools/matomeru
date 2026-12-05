package app

import (
	"cmp"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The generic duplicate and delete verbs every noun gets (standard
// actions): they act on the ref argument, else the selection, else the
// focused record, each record in its own change set, as record.retype does.
const (
	CmdRecordDuplicate = "record.duplicate"
	CmdRecordDelete    = "record.delete"
)

// SetDuplicateRelations names the relations record.duplicate copies when
// its relations argument is left out: outgoing, all or none.
const SetDuplicateRelations = "duplicate.relations"

func (a *App) registerRecordDuplicateDelete() {
	a.handle(CmdRecordDuplicate, a.recordDuplicate)
	a.handle(CmdRecordDelete, a.recordDelete)
}

// recordDuplicate copies each target record (data.Store.Duplicate): its
// values and, by the relations argument (default the setting
// duplicate.relations), its relations. One target may take an id for the
// copy.
func (a *App) recordDuplicate(s core.State, c core.Command) core.StepResult {
	refs, fromSel := a.retypeTargets(s, c)
	if len(refs) == 0 {
		a.say("nothing here to duplicate")
		return core.Next(s)
	}
	if fromSel {
		a.clearActiveVisual(s)
	}
	relations := cmp.Or(strings.TrimSpace(c.Arg("relations")), a.settingString(SetDuplicateRelations))
	id := ""
	if len(refs) == 1 {
		id = strings.TrimSpace(c.Arg("id"))
	}
	made, last := 0, core.Ref{}
	var firstErr error
	for _, ref := range refs {
		res, _, err := a.Store.Duplicate(data.DuplicateInput{Ref: ref, ID: id, Relations: relations}, User)
		if err != nil {
			firstErr = cmp.Or(firstErr, err)
			continue
		}
		made++
		last = res.To
	}
	switch {
	case made == 0 && firstErr != nil:
		a.fail("duplicate", firstErr)
	case made == 1:
		a.say("duplicated as %s · u undoes", data.RefText(last))
	default:
		a.say("duplicated %d records · u undoes the last", made)
	}
	return core.Next(s)
}

// recordDelete removes each target record with its relations
// (data.Store.Delete), each in its own change set, so u brings the last one
// back.
func (a *App) recordDelete(s core.State, c core.Command) core.StepResult {
	refs, fromSel := a.retypeTargets(s, c)
	if len(refs) == 0 {
		a.say("nothing here to delete")
		return core.Next(s)
	}
	if fromSel {
		a.clearActiveVisual(s)
	}
	deleted, last := 0, core.Ref{}
	var firstErr error
	for _, ref := range refs {
		if _, err := a.Store.Delete(ref, User); err != nil {
			firstErr = cmp.Or(firstErr, err)
			continue
		}
		deleted++
		last = ref
	}
	switch {
	case deleted == 0 && firstErr != nil:
		a.fail("delete", firstErr)
	case deleted == 1:
		a.say("deleted %s · u undoes", data.RefText(last))
	default:
		a.say("deleted %d records · u undoes the last", deleted)
	}
	return core.Next(s)
}
