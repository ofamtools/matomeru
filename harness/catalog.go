package harness

import (
	"maps"
	"slices"
)

// Where a listed harness is defined.
const (
	OriginBuiltin  = "builtin"  // only in defaults.json
	OriginUser     = "user"     // only in the user's harnesses.json
	OriginOverride = "override" // in defaults.json, with fields from harnesses.json
)

// Listed is one harness as the harness noun shows it: the resolved entry
// plus what the picker list leaves out (disabled, not installed) and where
// it is defined.
type Listed struct {
	Entry
	Disabled  bool   `json:"disabled"`
	Default   bool   `json:"default"`
	Origin    string `json:"origin"`
	AliasOf   string `json:"aliasOf,omitempty"`
	DefinedIn string `json:"definedIn,omitempty"`
}

// List returns every harness defaults.json and cfg define, sorted by ID:
// disabled ones, ones not installed and aliases included. installed marks
// which ones are on the machine (an ID absent from it is not installed).
// userFile is the path reported as definedIn of user-defined fields.
func List(installed []InstalledHarness, cfg FileConfig, userFile string) []Listed {
	defaults := DefaultConfigs()
	user := normalizedUserConfig(cfg)
	inv := map[string]InstalledHarness{}
	for _, h := range normalizeInstalled(installed) {
		inv[h.ID] = h
	}
	ids := slices.Sorted(maps.Keys(defaults))
	for id := range user {
		if _, ok := defaults[id]; !ok {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	def := normalizeID(cfg.Default)
	out := make([]Listed, 0, len(ids))
	for _, id := range ids {
		entry, ok := ResolveEntry(id, cfg)
		if !ok {
			continue
		}
		base, inDefaults := defaults[id]
		u, inUser := user[id]
		effective := overlayConfig(base, u, id)
		h := inv[id]
		entry.Installed = h.Installed || entry.Shell // a shell is always there
		entry.Configured = h.Configured
		entry.Executable = h.Executable
		l := Listed{Entry: entry, Disabled: effective.Disabled, Default: id == def, AliasOf: effective.AliasOf}
		switch {
		case inDefaults && inUser:
			l.Origin, l.DefinedIn = OriginOverride, userFile
		case inUser:
			l.Origin, l.DefinedIn = OriginUser, userFile
		default:
			l.Origin, l.DefinedIn = OriginBuiltin, "harness/"+DefaultsFile
		}
		out = append(out, l)
	}
	return out
}
