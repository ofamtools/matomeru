package app

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/tree"
)

// A verb reads the marks and visual range of a tree in one of two shapes:
//
//   - roots: the top-most selected rows, each standing for its subtree (a
//     parent selected with any of its descendants counts once; marks and the
//     visual range count together);
//   - flat: every selected row (the visual range, else the marks).
//
// The shape is data: a verb declares it as the default of its "selection"
// param (defaults/verbs), a binding row or caller passes the "selection"
// arg, and the work.selectionShape setting can override every verb's
// default. With no declaration a verb reads flat. Tables have no
// hierarchy, so both shapes read a table the same.
const (
	SelectionShapeRoots = "roots"
	SelectionShapeFlat  = "flat"
	// SelectionShapeVerb is the work.selectionShape value that leaves the
	// shape to each verb's declared default.
	SelectionShapeVerb = "verb"

	argSelection = "selection"
)

func isSelectionShape(v string) bool {
	return v == SelectionShapeRoots || v == SelectionShapeFlat
}

// selectionShape resolves how c reads a selection: its selection arg, else
// the work.selectionShape setting when it names a shape, else the default
// of the verb's declared selection param, else flat.
func (a *App) selectionShape(c core.Command) string {
	if v := c.Arg(argSelection); isSelectionShape(v) {
		return v
	}
	if a != nil && a.cfg != nil && a.cfg.Settings != nil {
		if v := a.cfg.Settings.String(SetWorkSelectionShape, SelectionShapeVerb); isSelectionShape(v) {
			return v
		}
	}
	if spec, ok := a.lookupCommandSpec(c.ID); ok {
		for _, p := range spec.Params {
			if p.Name != argSelection {
				continue
			}
			if v, _ := p.Default.(string); isSelectionShape(v) {
				return v
			}
		}
	}
	return SelectionShapeFlat
}

// treeSelectionRootRefs reads tm's marks and visual range as roots (the
// ochazuke tree's TopmostIDs) and returns the records they stand for. A
// group node or a virtual work row is passed through, never a root, so the
// records under it can still be roots; a copy drawn in a second group
// answers its record.
func treeSelectionRootRefs(tm *tree.Model, kind string) []core.Ref {
	ids := treeRecordIDs(tm, tm.SelectedIDs())
	if len(ids) == 0 {
		return nil
	}
	index := map[string]core.Ref{}
	treeRefIndex(tm.Nodes, index)
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		if ref, known := index[id]; known && ref.ID == "" {
			continue
		}
		kept = append(kept, id)
	}
	return treeRefsForIDs(tm.Nodes, kind, tree.TopmostIDs(tm.Nodes, kept))
}

// selectedRefsOfKind is the records of kind a verb acts on: the records of
// that kind in the selection read in the verb's shape, else the focused
// subject when it is one (an explicit target counts as the subject).
func (a *App) selectedRefsOfKind(s core.State, c core.Command, kind string) []core.Ref {
	refs, fromSel := a.targetRefs(s, c)
	var out []core.Ref
	for _, ref := range refs {
		if ref.Kind == kind && ref.ID != "" {
			out = append(out, ref)
		}
	}
	if fromSel && len(out) > 0 {
		a.clearActiveVisual(s)
	}
	return out
}

// selectedTaskIDs is the tasks a work verb acts on: its task arg, else the
// tasks of the selection read in the verb's shape, else the focused task
// (a note row answers its task).
func (a *App) selectedTaskIDs(s core.State, c core.Command) []string {
	if id := refArgID(c, "task", data.KindTask); id != "" {
		return []string{id}
	}
	if refs, fromSel := a.targetRefs(s, c); fromSel {
		var ids []string
		for _, ref := range refs {
			if ref.Kind == data.KindTask && ref.ID != "" {
				ids = append(ids, ref.ID)
			}
		}
		if len(ids) > 0 {
			a.clearActiveVisual(s)
			return ids
		}
	}
	if id, ok := a.resolveFocusedTaskID(s, c); ok {
		return []string{id}
	}
	return nil
}
