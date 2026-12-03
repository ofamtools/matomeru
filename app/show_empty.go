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

// showEmptyMode is the show-empty mode of every record page (the Show tab,
// an index pane, the record page modal): the session's choice when one was
// made and could not be saved, else the show.empty setting. The older
// show.emptyRelations no longer makes a page compact: only show.empty does.
func (a *App) showEmptyMode() string {
	if a.nav != nil && a.nav.showEmptyMode != "" {
		return a.nav.showEmptyMode
	}
	if a.cfg == nil || a.cfg.Settings == nil {
		return ShowEmptyShow
	}
	if a.cfg.Settings.String(SetShowEmptyMode, ShowEmptyShow) == ShowEmptyCompact {
		return ShowEmptyCompact
	}
	return ShowEmptyShow
}

// setShowEmpty sets the show-empty mode from action and saves it to the
// show.empty setting (kept for the session alone when it cannot be saved).
// "open" or "show" shows empty fields and sections, "close" or "compact"
// hides them, anything else toggles.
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
	saved := " · saved to show.empty"
	a.nav.showEmptyMode = ""
	if a.cfg != nil && a.cfg.Settings != nil && a.cfg.userSettings != nil {
		a.cfg.userSettings[SetShowEmptyMode] = next
		a.reloadSettings()
		a.applySettings()
		if _, err := a.writeConfig(settingsFileName, a.cfg.userSettings); err != nil {
			a.nav.showEmptyMode, saved = next, " · for this session"
			a.fail("save "+SetShowEmptyMode, err)
		}
	} else {
		a.nav.showEmptyMode, saved = next, " · for this session"
	}
	a.viewMemo.gen++
	if next == ShowEmptyShow {
		a.say("record page: showing empty fields and relations%s", saved)
	} else {
		a.say("record page: compact (only what has a value)%s", saved)
	}
	return core.Next(s)
}
