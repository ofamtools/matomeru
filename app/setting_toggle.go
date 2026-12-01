package app

import (
	"slices"

	"ofam.dev/ochazuke/core"
)

// standardArgSetting names the boolean setting the standard toggle verb flips
// when a binding row gives one: {"setting": "focus.hideNonPriorityProjects"}.
// One verb and one argument serve every on/off setting, so a key for any of
// them is a bindings.json row, not a new verb.
const standardArgSetting = "setting"

// booleanSettingNames are the settings the toggle verb's setting argument
// accepts.
func booleanSettingNames() []string {
	var out []string
	for _, p := range SettingSpecs() {
		if p.Type == core.ParamBool {
			out = append(out, p.Name)
		}
	}
	return out
}

// settingDefaultBool is a boolean setting's default; ok is false when name
// is not an on/off setting.
func settingDefaultBool(name string) (def, ok bool) {
	specs := SettingSpecs()
	i := slices.IndexFunc(specs, func(p core.ParamSpec) bool { return p.Name == name && p.Type == core.ParamBool })
	if i < 0 {
		return false, false
	}
	def, _ = specs[i].Default.(bool)
	return def, true
}

// toggleNamedSetting flips the boolean setting name, saves it and redraws.
func (a *App) toggleNamedSetting(s core.State, name string) core.StepResult {
	def, ok := settingDefaultBool(name)
	if !ok {
		a.say("toggle: %q is not an on/off setting", name)
		return core.Next(s)
	}
	on := a.toggleSetting(name, def)
	a.viewMemo.gen++
	a.say("%s = %t · saved", name, on)
	return core.Next(s)
}
