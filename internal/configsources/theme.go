package configsources

import (
	"encoding/json"
	"os"
	"time"

	"ofam.dev/matomeru/internal/config"
)

// ThemeSourceName is the record source (and kind) of the theme noun.
const ThemeSourceName = "theme"

// themeDefinedIn says where the built-in themes are defined.
const themeDefinedIn = "ochazuke ui/themes + internal/config/theme_tokens.json"

// themeCollection serves the themes a user can pick as theme records: the
// built-in presets (with Matomeru's tokens) and the named themes of
// themes.json's "themes" key, written back key by key (roles, tones). The
// theme in use is settings.json's ui.theme; a record's "active" says it.
func themeCollection(dir string, now func() time.Time) Collection {
	return Collection{
		Name: ThemeSourceName, Path: config.ThemesPath(dir), Key: config.ThemesKey, DefinedIn: themeDefinedIn,
		Builtins: func() map[string]map[string]any {
			out := map[string]map[string]any{}
			for name, t := range config.BuiltinThemes() {
				out[name] = config.ThemeRecordFields(t)
			}
			return out
		},
		Merged: func(path string) (Catalog, error) {
			doc, err := os.ReadFile(path)
			if err != nil && !os.IsNotExist(err) {
				return Catalog{}, err
			}
			entries := config.ThemeEntries(doc)
			out := map[string]map[string]any{}
			for name, t := range config.ThemeCatalog(doc) {
				fields := config.ThemeRecordFields(t)
				var e config.ThemeEntry
				if raw := entries[name]; len(raw) > 0 && json.Unmarshal(raw, &e) == nil {
					if e.Base != "" {
						fields[config.ThemeBaseField] = e.Base
					}
					fields["disabled"], fields["notes"] = e.Disabled, e.Notes
				}
				out[name] = fields
			}
			return Catalog{Records: out, Default: config.SettingTheme(config.SettingsPath(dir))}, nil
		},
		Validate:     decodeStrict[config.ThemeEntry],
		Refs:         map[string]string{config.ThemeBaseField: ThemeSourceName},
		Archive:      "disabled",
		HasDefault:   true,
		DefaultPath:  config.SettingsPath(dir),
		DefaultKey:   config.ThemeSetting,
		DefaultField: "active",
		Objects:      []string{"roles", "tones"},
		Category:     "Configuration",
		Now:          now,
	}
}
