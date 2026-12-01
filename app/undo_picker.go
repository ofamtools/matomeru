package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
)

// undoPickerModalID is the undo picker's modal id and binding scope: its
// picker-mode rows (T, r, o) live in app/bindings/undo.json.
const undoPickerModalID = "change.pick"

// Undo picker row look, by change state: the icon and the row token.
var undoPickerStateLook = map[string]struct{ icon, row string }{
	ChangeActive:       {"●", ""},
	ChangeUndone:       {"↺", "row.muted"},
	ChangePartlyUndone: {"◐", ""},
	ChangeRedone:       {"↻", "row.muted"},
}

// changePick opens the undo picker over every change set, the ones made on
// this page and by the user first. enter undoes the focused change alone,
// T undoes back to it, r redoes it, o shows it. It stays open after an
// action unless undo.pickerStaysOpen is off.
func (a *App) changePick(s core.State, _ core.Command) core.StepResult {
	origin := a.captureUndoContext(s)
	items, err := a.undoPickerItems(origin, time.Now())
	if err != nil {
		a.fail("list changes", err)
		return core.Next(s)
	}
	pm := picker.New("Undo a change", items)
	pm.MatchMode = a.matchMode()
	pm.Placeholder = "every change · enter undo this one · T undo back to here · r redo · o show"
	var mod *modal.PickerModal
	run := func(it picker.Item, ok bool, do changeUndoFunc) modal.Result {
		n, isNum := it.Data.(int64)
		if !ok || !isNum {
			return modal.Result{Handled: true, Status: "no change selected", SetStatus: true}
		}
		res, err := do(n, a.undoOnLater(), origin)
		a.reportChangeUndo(res, err)
		if !a.undoPickerStaysOpen() {
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit, Status: a.status, SetStatus: true}
		}
		if fresh, ferr := a.undoPickerItems(origin, time.Now()); ferr == nil {
			mod.SetItems(fresh)
		}
		return modal.Result{Handled: true, Mode: mod.Mode(), Status: a.status, SetStatus: true}
	}
	mod = a.newPickerModal(pm, modal.PickerOptions{
		ID:        undoPickerModalID,
		Scope:     undoPickerModalID,
		Title:     "Undo a change",
		WidthPct:  84,
		HeightPct: 78,
		PageSize:  14,
		Badges: func(*picker.Model) []ui.Badge {
			return []ui.Badge{{Text: "on later: " + a.undoOnLater(), Tone: "muted"}}
		},
		OnConfirm: func(it picker.Item) modal.Result { return run(it, true, a.changeUndo) },
		OnCommand: func(p *picker.Model, cmd core.Command) (modal.Result, bool) {
			it, ok := p.Focused()
			switch cmd.ID {
			case CmdChangeUndo:
				return run(it, ok, a.changeUndo), true
			case CmdChangeUndoTo:
				return run(it, ok, a.changeUndoTo), true
			case CmdChangeRedo:
				return run(it, ok, a.changeRedo), true
			case CmdChangeShow, CmdChangeOpen, CmdChangeYank:
				if !ok || it.Ref == nil {
					return modal.Result{Handled: true, Status: "no change selected", SetStatus: true}, true
				}
				target := *it.Ref
				return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit,
					Emit: []core.Command{{ID: cmd.ID, Target: &target, Source: undoPickerModalID, Actor: User}}}, true
			}
			return modal.Result{}, false
		},
	})
	return core.Next(a.pushModal(s, mod))
}

// undoPickerItems lists every change set: the user's changes made on the
// page under the picker first (best match first), then the rest newest first.
func (a *App) undoPickerItems(origin UndoOrigin, now time.Time) ([]picker.Item, error) {
	sets, states, err := a.changeSetStates()
	if err != nil {
		return nil, err
	}
	type row struct {
		item picker.Item
		rank int
	}
	rows := make([]row, 0, len(sets))
	uc := a.undoCtrlOrInit()
	for i := range sets {
		cs := &sets[i]
		orig, known := uc.origins[cs.Number]
		rank := 0
		if sameActorAs(cs.Actor, User) {
			rank = matchUndoRank(orig, known, cs, origin)
		}
		rows = append(rows, row{item: undoPickerItem(cs, states[i], orig, known, now), rank: rank})
	}
	slices.SortStableFunc(rows, func(x, y row) int { return y.rank - x.rank })
	items := make([]picker.Item, len(rows))
	for i, r := range rows {
		items[i] = r.item
	}
	return items, nil
}

func sameActorAs(a, b core.Actor) bool { return a.Kind == b.Kind && a.ID == b.ID }

func undoPickerItem(cs *data.ChangeSet, state string, orig UndoOrigin, known bool, now time.Time) picker.Item {
	look := undoPickerStateLook[state]
	id := strconv.FormatInt(cs.Number, 10)
	sub := []string{actorLabel(cs.Actor)}
	if label := orig.SpaceLabel; known && label != "" {
		sub = append(sub, label)
	}
	sub = append(sub, relativeTime(now, cs.CreatedAt), state)
	it := picker.Item{
		ID:       id,
		Title:    fmt.Sprintf("%s #%d  %s", look.icon, cs.Number, changeSummary(*cs)),
		Subtitle: strings.Join(sub, " · "),
		RowToken: look.row,
		Ref:      &core.Ref{Kind: KindChange, ID: id},
		Data:     cs.Number,
		Keywords: []string{cs.Action, actorLabel(cs.Actor), state},
	}
	for _, t := range cs.Targets() {
		it.Keywords = append(it.Keywords, data.RefText(t.Ref))
	}
	if n := len(keptConflicts(cs)); n > 0 {
		it.Badges = append(it.Badges, ui.Badge{Text: fmt.Sprintf("kept %d", n), Tone: "warning"})
	} else if len(cs.Conflicts) > 0 {
		it.Badges = append(it.Badges, ui.Badge{Text: fmt.Sprintf("%d conflicts", len(cs.Conflicts)), Tone: "warning"})
	}
	return it
}
