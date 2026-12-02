package config

import (
	_ "embed"
	"encoding/json"
	"maps"
	"path/filepath"

	oconfig "ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/ui"
)

// DefaultThemeTokens are Matomeru's own theme tokens, in themes.json form:
// laid over the chosen preset and under the user's themes.json.
//
//go:embed theme_tokens.json
var DefaultThemeTokens []byte

// Theme catalog names: the user's file, its key of named themes, the setting
// that picks the theme in use, and the theme used when none is picked.
const (
	ThemesFileName   = "themes.json"
	ThemesKey        = "themes"
	ThemeSetting     = "ui.theme"
	DefaultThemeName = "ochazuke-dark"
	// ThemeBaseField names, on a theme entry, the theme it starts from.
	ThemeBaseField = "base"
	// SettingsFileName is the settings file the theme setting lives in.
	SettingsFileName = "settings.json"
)

// ThemeEntry is one named theme of themes.json: a partial theme laid over
// the theme Base names (its own built-in, or DefaultThemeName for a new one).
type ThemeEntry struct {
	Base            string                  `json:"base,omitempty"`
	Dark            *bool                   `json:"dark,omitempty"`
	Density         string                  `json:"density,omitempty"`
	BorderStyle     string                  `json:"borderStyle,omitempty"`
	CardBorderStyle string                  `json:"cardBorderStyle,omitempty"`
	Roles           map[string]string       `json:"roles,omitempty"`
	Tones           map[string]ui.ToneStyle `json:"tones,omitempty"`
	Disabled        bool                    `json:"disabled,omitempty"`
	Notes           string                  `json:"notes,omitempty"`
}

// ThemesPath returns dir/themes.json.
func ThemesPath(dir string) string { return filepath.Join(dir, ThemesFileName) }

// SettingsPath returns dir/settings.json.
func SettingsPath(dir string) string { return filepath.Join(dir, SettingsFileName) }

// BuiltinThemes are the built-in themes by name: each ochazuke preset with
// Matomeru's own tokens laid over it.
func BuiltinThemes() map[string]ui.Theme {
	out := map[string]ui.Theme{}
	for _, t := range ui.ThemePresets() {
		if withTokens, err := oconfig.LoadTheme(DefaultThemeTokens, t); err == nil {
			withTokens.Version = t.Version
			t = withTokens
		}
		out[t.Name] = t
	}
	return out
}

// ThemeEntries reads the named themes of a themes.json document (JSONC).
func ThemeEntries(doc []byte) map[string]json.RawMessage {
	var file struct {
		Themes map[string]json.RawMessage `json:"themes"`
	}
	if len(doc) == 0 || json.Unmarshal(oconfig.StripJSONC(doc), &file) != nil {
		return nil
	}
	return file.Themes
}

// ThemeBase is the theme the named theme starts from: the base its entry
// names, else the name itself when it is a built-in, else DefaultThemeName.
func ThemeBase(name string, entry json.RawMessage, builtins map[string]ui.Theme) string {
	var e ThemeEntry
	if len(entry) > 0 && json.Unmarshal(entry, &e) == nil && e.Base != "" && e.Base != name {
		return e.Base
	}
	if _, ok := builtins[name]; ok {
		return name
	}
	return DefaultThemeName
}

// ApplyThemeEntry lays a named theme's entry over theme (a partial theme;
// "base" is read by ThemeBase, not here) and names the result name.
func ApplyThemeEntry(theme ui.Theme, name string, entry json.RawMessage) ui.Theme {
	if len(entry) > 0 {
		if t, err := oconfig.LoadTheme(entry, theme); err == nil {
			theme = t
		}
	}
	theme.Name = name
	return theme
}

// ThemeCatalog is every theme a user can pick: the built-ins, each with its
// themes.json entry laid over it, and the themes.json entries that name a
// new theme, each over its base. The global roles and tones of themes.json
// apply to every theme when it is drawn and are not part of a theme here.
func ThemeCatalog(doc []byte) map[string]ui.Theme {
	builtins := BuiltinThemes()
	entries := ThemeEntries(doc)
	out := make(map[string]ui.Theme, len(builtins)+len(entries))
	maps.Copy(out, builtins)
	for name, entry := range entries {
		base := builtins[ThemeBase(name, entry, builtins)]
		out[name] = ApplyThemeEntry(base, name, entry)
	}
	return out
}

// ThemeRecordFields is a theme as a record's fields, in themes.json names.
func ThemeRecordFields(t ui.Theme) map[string]any {
	out := map[string]any{
		"dark":            t.Dark,
		"density":         t.Density,
		"borderStyle":     t.BorderStyle,
		"cardBorderStyle": t.CardBorderStyle,
		"roles":           anyMap(t.Roles),
		"tones":           map[string]any{},
	}
	tones := out["tones"].(map[string]any)
	for k, v := range t.Tones {
		var m map[string]any
		if raw, err := json.Marshal(v); err == nil && json.Unmarshal(raw, &m) == nil {
			tones[k] = m
		}
	}
	return out
}

// SettingTheme is the theme the settings file at path picks (ui.theme),
// DefaultThemeName when it picks none.
func SettingTheme(path string) string {
	var s map[string]any
	if readJSON(path, &s) == nil {
		if v, ok := s[ThemeSetting].(string); ok && v != "" {
			return v
		}
	}
	return DefaultThemeName
}

func anyMap[V any](m map[string]V) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
