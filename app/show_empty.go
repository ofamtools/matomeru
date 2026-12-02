package app

import (
	"ofam.dev/ochazuke/core"
)

// The record page's show-empty modes (setting show.empty).
const (
	// ShowEmptyShow lists every field and record column, set or not, and
	// every relation section, empty or not.
	ShowEmptyShow = "show"
	// ShowEmptyCompact lists only what holds a value; empty relation
	// sections fold behind one row (show.hideEmptyRelations) or are left out.
	ShowEmptyCompact = "compact"
)

// showEmptyMode is the record page's show-empty mode: the session's choice
// (show.fold.toggle, the Show view cycle) when made, else the show.empty
// setting. The older show.emptyRelations=false still means compact (alias
// for one release).
func (a *App) showEmptyMode() string {
	if a.nav != nil && a.nav.showEmptyMode != "" {
		return a.nav.showEmptyMode
	}
	if a.cfg == nil || a.cfg.Settings == nil {
		return ShowEmptyShow
	}
	if !a.cfg.Settings.Bool(SetShowEmpty, true) {
		return ShowEmptyCompact
	}
	if a.cfg.Settings.String(SetShowEmptyMode, ShowEmptyShow) == ShowEmptyCompact {
		return ShowEmptyCompact
	}
	return ShowEmptyShow
}

// setShowEmpty sets the session's show-empty mode from action: "open" or
// "show" shows empty fields and sections, "close" or "compact" hides them,
// anything else toggles.
func (a *App) setShowEmpty(s core.State, action string) core.StepResult {
	next := ShowEmptyShow
	switch action {
	case "open", "open_all", ShowEmptyShow:
	case "close", "close_all", ShowEmptyCompact:
		next = ShowEmptyCompact
	default:
		if a.showEmptyMode() == ShowEmptyShow {
			next = ShowEmptyCompact
		}
	}
	a.nav.showEmptyMode = next
	a.viewMemo.gen++
	if next == ShowEmptyShow {
		a.say("record page: showing empty fields and relations")
	} else {
		a.say("record page: compact (only what has a value)")
	}
	return core.Next(s)
}
