package app

import (
	"fmt"
	"slices"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// Daily focus across project lists. While today has priority projects (g Z)
// and focus.hideNonPriorityProjects is on, every surface that lists projects,
// or records grouped under a project, keeps only today's priority projects
// and the capture bucket; records with no project stay. Each surface calls
// the same predicate (data.FocusKeepsProject through focusKeepsProject) and
// puts focusProjectsKey in its cache key. An explicit pinned project scope
// (scope mode "project") wins: the focus narrowing steps aside while it is on.

// CmdSettingToggle flips any boolean setting, named by its "name" argument;
// binding rows give the name, so one verb serves every on/off setting.
const CmdSettingToggle = "setting.toggle"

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
	return []ui.Badge{{Text: fmt.Sprintf("%s focus: %d priority today · g - shows all", views.FocusPriorityMark, a.focusProjectsCount()), Tone: "accent"}}
}

// focusProjectsChromeChip is the chrome chip while project lists are
// narrowed; ui.scopeModeChrome turns it off with the scope chip.
func (a *App) focusProjectsChromeChip() string {
	if !a.focusHidesProjects() || !a.scopeModeChromeEnabled() {
		return ""
	}
	return fmt.Sprintf("%s Focus: %d projects", views.FocusPriorityMark, a.focusProjectsCount())
}

// --- the setting.toggle verb ------------------------------------------------------

func settingToggleSpec() core.CommandSpec {
	return core.CommandSpec{ID: CmdSettingToggle, Description: "Turn a boolean setting on or off (the binding row names it)", Params: []core.ParamSpec{
		{Name: "name", Type: core.ParamString, Required: true, Enum: booleanSettingNames(), Description: "the setting to flip"},
	}}
}

// booleanSettingNames are the settings setting.toggle can flip.
func booleanSettingNames() []string {
	var out []string
	for _, p := range SettingSpecs() {
		if p.Type == core.ParamBool {
			out = append(out, p.Name)
		}
	}
	return out
}

func settingDefaultBool(name string) (bool, bool) {
	specs := SettingSpecs()
	i := slices.IndexFunc(specs, func(p core.ParamSpec) bool { return p.Name == name && p.Type == core.ParamBool })
	if i < 0 {
		return false, false
	}
	def, _ := specs[i].Default.(bool)
	return def, true
}

func (a *App) settingToggle(s core.State, c core.Command) core.StepResult {
	name := c.Arg("name")
	def, ok := settingDefaultBool(name)
	if !ok {
		a.say("setting.toggle: %q is not an on/off setting", name)
		return core.Next(s)
	}
	on := a.toggleSetting(name, def)
	a.viewMemo.gen++
	a.say("%s = %t · saved", name, on)
	return core.Next(s)
}

// focusProjectsBindings are the keys that show all projects again (or narrow
// back to today's focus): H on the Focus page and g - everywhere.
func focusProjectsBindings() []core.Binding {
	args := map[string]any{"name": SetFocusHideNonPriority}
	return []core.Binding{
		with(bind(ModeNormal, views.ScopeFocusCenter, "H", CmdSettingToggle, "hide others"), args),
		with(bind(ModeNormal, "", "g -", CmdSettingToggle, "focus: all projects"), args),
	}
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
