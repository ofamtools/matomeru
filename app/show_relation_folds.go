package app

import (
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
)

// Relations as rows on the record page an index pane and the record page
// modal draw (views.ShowOptions.RelationRows): each relation is a row of the
// field list that folds like a tree row. The fold verbs are show.fold.toggle's
// (its "to" argument open or close, else a toggle): on a relation row they
// fold that row, on a record under it they fold the row and put the focus
// back on it; anywhere else show.fold.toggle keeps its show-empty meaning.
const (
	SetIndexPaneRelationRows  = "index.paneRelationRows"
	SetIndexPaneRelationCards = "index.paneRelationCards"
)

// relationFoldKey names one relation row of one record's page.
func relationFoldKey(ref core.Ref, section string) string {
	return data.RefText(ref) + "|" + section
}

// hostRelationOptions fits opts to a host that draws ref's record page in
// an index pane or the record page modal: relations as rows (setting
// index.paneRelationRows), unfolded ones as cards (index.paneRelationCards),
// and which rows of ref's page are unfolded.
func (a *App) hostRelationOptions(opts views.ShowOptions, ref core.Ref) views.ShowOptions {
	opts.RelationRows, opts.RelationCards = true, true
	if a != nil && a.cfg != nil && a.cfg.Settings != nil {
		opts.RelationRows = a.cfg.Settings.Bool(SetIndexPaneRelationRows, true)
		opts.RelationCards = a.cfg.Settings.Bool(SetIndexPaneRelationCards, true)
	}
	if !opts.RelationRows || a == nil || a.nav == nil {
		return opts
	}
	prefix := relationFoldKey(ref, "")
	for key, open := range a.nav.relationFolds {
		if section, ok := strings.CutPrefix(key, prefix); ok && open {
			if opts.ExpandedRelations == nil {
				opts.ExpandedRelations = map[string]bool{}
			}
			opts.ExpandedRelations[section] = true
		}
	}
	return opts
}

// foldRelation folds or unfolds the relation row n is (facts.relationRow)
// or sits under (facts.relationCard) on ref's page: action "open", "close",
// else a toggle. It returns the node to focus ("" keeps the focus) and
// whether n is part of a relation row at all.
func (a *App) foldRelation(ref core.Ref, n *ui.ViewNode, action string) (string, bool) {
	if n == nil {
		return "", false
	}
	section, _ := n.Facts["foldKey"].(string)
	if section == "" {
		return "", false
	}
	key := relationFoldKey(ref, section)
	open := a.nav.relationFolds[key]
	onCard := n.Facts["relationCard"] == true
	switch {
	case onCard:
		open = action == "open" // a record under the row: close (or toggle) folds its row
	case action == "open":
		open = true
	case action == "close":
		open = false
	default:
		open = !open
	}
	if count, _ := n.Facts["count"].(int); !onCard && count == 0 {
		label, _ := n.Facts["label"].(string)
		a.say("no %s yet · + adds", strings.ToLower(label))
		return "", true
	}
	if a.nav.relationFolds == nil {
		a.nav.relationFolds = map[string]bool{}
	}
	if open {
		a.nav.relationFolds[key] = true
	} else {
		delete(a.nav.relationFolds, key)
	}
	a.viewMemo.gen++
	if !onCard || open {
		return "", true
	}
	card, _ := n.Facts["foldCard"].(string)
	row, _ := n.Facts["foldRow"].(string)
	return strings.TrimSuffix(n.ID, card) + row, true
}

// relationFoldInFocus is foldRelation on the focused node of the page in
// focus (an index pane, a Show tab).
func (a *App) relationFoldInFocus(s core.State, action string) (core.State, bool) {
	ref, ok := a.shownInFocus(s)
	if !ok {
		return s, false
	}
	root := a.View(s)
	focus, ok := a.foldRelation(ref, root.Find(s.ActiveFrame().FocusID), action)
	if ok && focus != "" {
		s = withFocus(s, focus)
	}
	return s, ok
}

// recordPageRelationFold is show.fold.toggle in the record page modal: on a
// relation row or a record under one it folds there and moves the modal's
// own focus; elsewhere the app's handler answers (show-empty).
func (a *App) recordPageRelationFold(ref core.Ref, cmd core.Command, focusID string) modal.Result {
	page := a.recordPage(ref, focusID, 0)
	focus, ok := a.foldRelation(ref, page.Find(focusID), cmd.Arg("to"))
	if !ok {
		return modal.Result{}
	}
	return modal.Result{Handled: true, FocusID: focus}
}
