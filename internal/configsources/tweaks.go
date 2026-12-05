package configsources

import (
	"path/filepath"
	"time"

	"ofam.dev/matomeru/internal/config"
)

// TweakSourceName is the record source (and kind) of the ui.tweak noun: the
// saved sets of UI changes (override rules over the view tree).
const TweakSourceName = "ui.tweak"

// TweaksFileName is the file in the config directory holding every tweak.
const TweaksFileName = "tweaks.json"

// TweaksKey is the file's key holding the tweaks by name; the file's
// "default" key names the active tweak (the one node writes go to).
const TweaksKey = "tweaks"

// WorkingTweak is the tweak the first node write creates when no tweak is
// active.
const WorkingTweak = "working"

// Fields of a tweak entry.
const (
	TweakRules      = "rules"      // the working rules ([]OverrideRule as JSON)
	TweakSavedRules = "savedRules" // the rules as last published
	TweakLoaded     = "loaded"     // applied to the screen
	TweakLoadedAt   = "loadedAt"   // apply order (later wins)
	TweakActive     = "active"     // the collection default: node writes go here
	TweakDirty      = "dirty"      // served: rules differ from savedRules
)

// TweaksPath is tweaks.json in the config directory dir.
func TweaksPath(dir string) string { return filepath.Join(dir, TweaksFileName) }

// TweakEntry is one tweak as tweaks.json keeps it. Rules hold ochazuke's
// override rules (ui.OverrideRule: id, when, set, unset, parent, index,
// source) as JSON objects, so any path a rule may set is kept as written.
type TweakEntry struct {
	Rules      []map[string]any `json:"rules,omitempty"`
	SavedRules []map[string]any `json:"savedRules,omitempty"`
	Loaded     bool             `json:"loaded,omitempty"`
	LoadedAt   string           `json:"loadedAt,omitempty"`
	Task       string           `json:"task,omitempty"`
	Notes      string           `json:"notes,omitempty"`
	Disabled   bool             `json:"disabled,omitempty"`
}

// tweakCollection serves tweaks.json's tweaks as ui.tweak records, written
// back field by field like every other collection. There are no built-ins;
// the file's "default" key is the active tweak (served as "active"), and
// "dirty" is served from the entry (rules differ from savedRules).
func tweakCollection(dir string, now func() time.Time) Collection {
	return Collection{
		Name: TweakSourceName, Path: TweaksPath(dir), Key: TweaksKey, DefinedIn: TweaksFileName,
		Builtins: func() map[string]map[string]any { return nil },
		Merged: func(path string) (Catalog, error) {
			file := map[string]any{}
			if err := config.ReadJSONC(path, &file); err != nil {
				return Catalog{}, err
			}
			entries, _ := file[TweaksKey].(map[string]any)
			out := make(map[string]map[string]any, len(entries))
			for name, v := range entries {
				fields, _ := v.(map[string]any)
				fields = cloneMap(fields)
				fields[TweakDirty] = !equalJSON(orEmptyList(fields[TweakRules]), orEmptyList(fields[TweakSavedRules]))
				out[name] = fields
			}
			def, _ := file[FieldDefault].(string)
			return Catalog{Records: out, Default: def}, nil
		},
		Validate:       decodeStrict[TweakEntry],
		Refs:           map[string]string{"task": "task"},
		Archive:        "disabled",
		HasDefault:     true,
		DefaultField:   TweakActive,
		Derived:        []string{TweakDirty},
		Category:       "Configuration",
		CommandAliases: []string{"tweak", "tweaks"},
		Now:            now,
	}
}

// orEmptyList is v, or an empty list for nil, so absent and [] compare equal.
func orEmptyList(v any) any {
	if v == nil {
		return []any{}
	}
	return v
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}
