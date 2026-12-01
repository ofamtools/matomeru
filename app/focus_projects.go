package app

import (
	"fmt"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/ui"
)

// Daily focus across project lists. While today has priority projects (g Z)
// and focus.hideNonPriorityProjects is on, every surface that lists projects,
// or records grouped under a project, keeps only today's priority projects
// and the capture bucket; records with no project stay. Each surface calls
// the same predicate (data.FocusKeepsProject through focusKeepsProject) and
// puts focusProjectsKey in its cache key. An explicit pinned project scope
// (scope mode "project") wins: the focus narrowing steps aside while it is on.

// focusHidesProjects reports whether project lists are narrowed to today's
// focus right now.
func (a *App) focusHidesProjects() bool {
	return a.focus != nil && a.focusSetting(SetFocusHideNonPriority) &&
		a.activeScopeMode() != ScopeModeProject && data.FocusNarrowsProjects(a.focus.cfg, a.now())
}

// focusFilterRecords keeps the records whose root project the focus keeps.
func (a *App) focusFilterRecords(items []data.Record) []data.Record {
	if !a.focusHidesProjects() {
		return items
	}
	return data.FilterFocusProjects(items, a.focus.cfg, a.now(), a.recordRootProjectID)
}

// focusProjectsKey is the cache-key part the focus narrowing decides.
func (a *App) focusProjectsKey() string {
	if !a.focusHidesProjects() {
		return ""
	}
	return data.FocusProjectsKey(a.focus.cfg, a.now())
}

// focusProjectsCount is how many priority projects today's focus keeps.
func (a *App) focusProjectsCount() int {
	return len(data.TodaysPriorityProjects(a.focus.cfg, a.now()))
}

// focusProjectsBadges is the accent badge a narrowed list carries, so hidden
// projects are never a mystery; nil while nothing is narrowed.
func (a *App) focusProjectsBadges() []ui.Badge {
	if !a.focusHidesProjects() {
		return nil
	}
	text := fmt.Sprintf("%s focus: %d priority today", views.FocusPriorityMark, a.focusProjectsCount())
	if keys := a.recordBindingKeys(CmdStandardToggle, "", focusProjectsToggleArgs()); keys != "" {
		text += " · " + keys + " shows all"
	}
	return []ui.Badge{{Text: text, Tone: "accent"}}
}

// focusProjectsChromeChip is the chrome chip while project lists are
// narrowed; ui.scopeModeChrome turns it off with the scope chip.
func (a *App) focusProjectsChromeChip() string {
	if !a.focusHidesProjects() || !a.scopeModeChromeEnabled() {
		return ""
	}
	return fmt.Sprintf("%s Focus: %d projects", views.FocusPriorityMark, a.focusProjectsCount())
}

// focusProjectsToggleArgs are the args of the app/bindings/focus.json rows
// (H on the Focus page, g * everywhere) that show all projects again or
// narrow back to today's focus: the standard toggle verb naming the setting.
func focusProjectsToggleArgs() map[string]any {
	return map[string]any{standardArgSetting: SetFocusHideNonPriority}
}

// focusFilterPanes keeps the panes whose root project the focus keeps; a
// pane with no task stays.
func (a *App) focusFilterPanes(panes []data.Record, taskByID map[string]data.Record) []data.Record {
	if !a.focusHidesProjects() {
		return panes
	}
	taskSchema := a.schema(data.KindTask)
	return data.FilterFocusProjects(panes, a.focus.cfg, a.now(), func(p data.Record) string {
		if _, ref := resolvePaneProjectFromTasks(p, taskSchema, taskByID); ref != nil {
			return ref.ID
		}
		return ""
	})
}
