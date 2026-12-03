package app

import (
	"context"
	"slices"
	"strconv"
	"sync"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// The change noun: every change set of the store, read-only, served by the
// change record source (data/nouns/change.json names it). A change's ID is
// its change set number.
const (
	KindChange       = "change"
	changeSourceName = "change"
)

// Undo states of a change, as its state field shows them.
const (
	ChangeActive       = "active"
	ChangeUndone       = "undone"
	ChangePartlyUndone = "partly undone"
	ChangeRedone       = "redone"
)

// registerChangeSource registers the change record source: one record per
// change set, newest first, listed again whenever a change set is written.
func (a *App) registerChangeSource() {
	a.RegisterRecordSource(changeSourceName, RecordSourceFuncs{
		List: func(_ context.Context, kind string) ([]data.Record, error) { return a.changeRecords(kind) },
		Rev: func(string) int64 {
			if a.Store == nil {
				return 0
			}
			n, _ := a.Store.LatestChangeSetNumber()
			return n
		},
	})
}

func (a *App) changeRecords(kind string) ([]data.Record, error) {
	sets, states, err := a.changeSetStates()
	if err != nil {
		return nil, err
	}
	out := make([]data.Record, 0, len(sets))
	for i, cs := range sets {
		out = append(out, a.changeRecord(kind, cs, states[i]))
	}
	return out, nil
}

// changeSetCache holds every change set read so far, newest first: a
// change set never changes once written, so a later read adds only the ones
// written since (undo states are worked out again from the whole list).
type changeSetCache struct {
	mu     sync.Mutex
	sets   []data.ChangeSet
	newest int64
}

// changeSetStates returns every change set, newest first, with its undo
// state.
func (a *App) changeSetStates() ([]data.ChangeSet, []string, error) {
	if a.Store == nil {
		return nil, nil, nil
	}
	c := &a.ext.changes
	c.mu.Lock()
	defer c.mu.Unlock()
	fresh, err := a.Store.ChangeSetsSince(c.newest) // oldest first
	if err != nil {
		return nil, nil, err
	}
	if len(fresh) > 0 {
		next := make([]data.ChangeSet, 0, len(c.sets)+len(fresh))
		for i := len(fresh) - 1; i >= 0; i-- {
			next = append(next, fresh[i])
		}
		c.sets = append(next, c.sets...)
		c.newest = fresh[len(fresh)-1].Number
	}
	sets := slices.Clone(c.sets)
	undone, redone := data.UndoStateOf(sets)
	partial := map[int64]bool{} // change set -> its live undo kept something
	for _, cs := range sets {
		if cs.Action == "undo" && !redone[cs.Number] && hasKept(cs) {
			partial[cs.UndoOf] = true
		}
	}
	states := make([]string, len(sets))
	for i, cs := range sets {
		states[i] = changeState(cs, undone, redone, partial)
	}
	return sets, states, nil
}

func hasKept(cs data.ChangeSet) bool {
	for _, c := range cs.Conflicts {
		if c.Kind == data.ConflictKept {
			return true
		}
	}
	return false
}

func changeState(cs data.ChangeSet, undone map[int64]int, redone, partial map[int64]bool) string {
	switch {
	case cs.Action == "undo" && redone[cs.Number]:
		return ChangeRedone
	case undone[cs.Number] > 0 && partial[cs.Number]:
		return ChangePartlyUndone
	case undone[cs.Number] > 0:
		return ChangeUndone
	}
	return ChangeActive
}

// changeRecord projects one change set as a change record. It runs on the
// record source's background goroutine, so it reads only the change set.
func (a *App) changeRecord(kind string, cs data.ChangeSet, state string) data.Record {
	targets := make([]any, 0, len(cs.Targets()))
	for _, t := range cs.Targets() {
		targets = append(targets, data.RefText(t.Ref))
	}
	changes := make([]any, 0, len(cs.Changes))
	for _, ch := range cs.Changes {
		changes = append(changes, changeLine(ch))
	}
	conflicts := make([]any, 0, len(cs.Conflicts))
	for _, c := range cs.Conflicts {
		conflicts = append(conflicts, c.Kind+": "+c.Message)
	}
	fields := map[string]any{
		"number":    cs.Number,
		"at":        cs.CreatedAt.UTC().Format(data.TimeFormat),
		"actor":     actorLabel(cs.Actor),
		"action":    cs.Action,
		"summary":   changeSummary(cs),
		"targets":   targets,
		"changes":   changes,
		"conflicts": conflicts,
		"state":     state,
		"partial":   hasKept(cs),
	}
	if cs.UndoOf > 0 {
		fields["undoOf"] = map[string]any{"kind": kind, "id": strconv.FormatInt(cs.UndoOf, 10)}
	}
	rec := data.Record{Kind: kind, ID: strconv.FormatInt(cs.Number, 10), Fields: fields, CreatedAt: cs.CreatedAt, UpdatedAt: cs.CreatedAt}
	return rec
}

func changeSummary(cs data.ChangeSet) string {
	if cs.Summary != "" {
		return cs.Summary
	}
	return cs.Action
}

func actorLabel(a core.Actor) string {
	if a.ID == "" {
		return a.Kind
	}
	return a.Kind + ":" + a.ID
}

// changeLine is one change as text: "task:abc title: old → new".
func changeLine(ch data.FieldChange) string {
	head := data.RefText(ch.Ref) + " " + ch.Op
	if ch.Field != "" {
		head = data.RefText(ch.Ref) + " " + ch.Field
	}
	switch ch.Op {
	case data.OpCreate, data.OpDelete, data.OpRelate, data.OpUnrelate:
		return head
	}
	return head + ": " + clip(data.Text(ch.Old), 40) + " → " + clip(data.Text(ch.New), 40)
}
