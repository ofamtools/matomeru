package app

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	settingsdefaults "ofam.dev/matomeru/defaults/settings"
	"ofam.dev/ochazuke/core"
)

// The setting and route nouns list the configuration the app runs with:
// every setting in effect (declared or read only from settings.json) with
// its value, and every route of the embedded defaults and routes.json.

func (a *App) registerConfigDefinitions() {
	a.registerDefinitionSource("settings", (*App).settingDefinitions, (*App).settingsStamp)
	a.registerDefinitionSource("routes", (*App).routeDefinitions, (*App).routesStamp)
}

// settingsStamp moves when the settings are reloaded (a new Settings value)
// or the user's file gains or loses a key.
func (a *App) settingsStamp() []any {
	return []any{a.cfg.Settings, len(a.cfg.userSettings)}
}

// routesStamp moves when the routes are loaded again or a noun is
// registered (a route's subject reference).
func (a *App) routesStamp() []any {
	a.routeSet()
	return []any{a.nav.routing.set, a.Store.Registry().Revision()}
}

// settingDefinitions lists every setting in effect, by key: its value, its
// built-in default, and what its spec declares (type, choices, description).
func (a *App) settingDefinitions() []definition {
	if a.cfg.Settings == nil {
		return nil
	}
	merged := a.cfg.Settings.Merged()
	defaults := DefaultSettings()
	specs := map[string]core.ParamSpec{}
	for _, sp := range SettingSpecs() {
		specs[sp.Name] = sp
	}
	out := make([]definition, 0, len(merged))
	for _, key := range slices.Sorted(maps.Keys(merged)) {
		sp, declared := specs[key]
		fields := map[string]any{
			"key": key, "value": merged[key], "default": defaults[key], "group": settingGroup(key),
			"type": cmp.Or(string(sp.Type), valueType(merged[key])), "enum": sp.Enum, "description": sp.Description,
			"declared": declared,
		}
		source, definedIn := a.settingOrigin(key)
		out = append(out, definition{ID: key, Fields: fields, Source: source, DefinedIn: definedIn})
	}
	return out
}

// settingOrigin is user-config when settings.json sets key, else built in.
func (a *App) settingOrigin(key string) (string, string) {
	if _, ok := a.cfg.userSettings[key]; ok {
		return data.ProvenanceUserConfig, a.configPath(settingsFileName)
	}
	return data.ProvenanceBuiltin, defaultSettingsDir
}

// settingGroup is the key's Settings section (catalog/sections.json:
// "interface" for ui.theme), else the key's prefix; a key with neither has
// none.
func settingGroup(key string) string {
	if id, ok := settingsdefaults.MustLoad().SectionOf(key); ok {
		return id
	}
	group, _, ok := strings.Cut(key, ".")
	if !ok {
		return ""
	}
	return group
}

// valueTypes names the type of a setting no spec declares, by its value.
var valueTypes = []struct {
	is   func(any) bool
	name core.ParamType
}{
	{func(v any) bool { _, ok := v.(bool); return ok }, core.ParamBool},
	{func(v any) bool { _, ok := v.(string); return ok }, core.ParamString},
	{func(v any) bool { _, ok := v.(int); return ok }, core.ParamInt},
	{func(v any) bool { _, ok := v.(float64); return ok }, core.ParamFloat},
	{func(v any) bool { _, ok := v.([]any); return ok }, core.ParamList},
	{func(v any) bool { _, ok := v.(map[string]any); return ok }, core.ParamObject},
}

func valueType(v any) string {
	for _, t := range valueTypes {
		if t.is(v) {
			return string(t.name)
		}
	}
	return ""
}

// routeDefinitions lists every route, by <subjectKind>.<name>, with its
// own provenance (the file it was read from).
func (a *App) routeDefinitions() []definition {
	reg := a.Store.Registry()
	all := a.routeSet().All()
	out := make([]definition, 0, len(all))
	for _, r := range all {
		fields := r.Fields()
		delete(fields, "source")
		delete(fields, "definedIn")
		fields["page"] = refValue(data.KindPage, r.Page)
		if _, ok := reg.Get(r.SubjectKind); ok {
			fields["subject"] = refValue(kindNoun, r.SubjectKind)
		}
		out = append(out, definition{ID: r.Key(), Fields: fields, Source: cmp.Or(r.Source, data.ProvenanceBuiltin), DefinedIn: r.DefinedIn})
	}
	return out
}
