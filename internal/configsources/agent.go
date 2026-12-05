package configsources

import (
	"time"

	"ofam.dev/matomeru/internal/config"
)

// Record source names of the agent configuration nouns (their noun files'
// recordSource, and their kinds).
const (
	AgentProfileSourceName  = "agent.profile"
	PromptSegmentSourceName = "prompt.segment"
	AgentRoleSourceName     = "agent.role"
)

// Where the agent built-ins are defined.
const (
	agentDefaultsFile         = "internal/config/agent_defaults.json"
	promptSegmentDefaultsFile = "internal/config/prompt_segment_defaults.json"
)

// ModelKind is the stored model noun agent profiles name in "model".
const ModelKind = "model"

// Collections returns the config-file collections served as nouns over the
// config directory dir: agent profiles and roles (agent_profiles.json),
// prompt segments (prompt_segments.json), themes (themes.json, with the
// theme in use in settings.json) and the saved sets of UI changes
// (tweaks.json). They read the catalogs through the
// loaders every dispatcher uses, so an edit is what `mtm agent profiles` and
// `mtm agent compose` see next.
func Collections(dir string, now func() time.Time) []Collection {
	profiles := config.AgentProfilesPath(dir)
	return []Collection{
		{
			Name: AgentProfileSourceName, Path: profiles, Key: "profiles", DefinedIn: agentDefaultsFile,
			Builtins: func() map[string]map[string]any {
				return jsonMaps(config.DefaultAgentProfiles(), "id", FieldBuiltIn)
			},
			Merged: func(path string) (Catalog, error) {
				cat, err := config.LoadAgentProfiles(path)
				return Catalog{Records: jsonMaps(cat.Profiles, FieldBuiltIn), Default: cat.Default}, err
			},
			Validate:   decodeStrict[config.AgentProfile],
			Refs:       map[string]string{"role": AgentRoleSourceName, "harness": HarnessSourceName, "model": ModelKind},
			Archive:    "disabled",
			HasDefault: true,
			Now:        now,
		},
		{
			Name: AgentRoleSourceName, Path: profiles, Key: "roles", DefinedIn: agentDefaultsFile,
			Builtins: func() map[string]map[string]any {
				return jsonMaps(rolesOf(config.DefaultAgentProfileCatalog()))
			},
			Merged: func(path string) (Catalog, error) {
				cat, err := config.LoadAgentProfiles(path)
				return Catalog{Records: jsonMaps(rolesOf(cat))}, err
			},
			Validate: decodeStrict[config.StepNudge],
			Whole:    true,
			Aliases:  map[string]string{"roleNudges": "roles"},
			Now:      now,
		},
		{
			Name: PromptSegmentSourceName, Path: config.PromptSegmentsPath(dir), Key: "segments", DefinedIn: promptSegmentDefaultsFile,
			Builtins: func() map[string]map[string]any {
				return jsonMaps(config.DefaultPromptSegments(), "id", FieldBuiltIn)
			},
			Merged: func(path string) (Catalog, error) {
				cat, err := config.LoadPromptSegments(path)
				return Catalog{Records: jsonMaps(cat.Segments, FieldBuiltIn), Default: cat.Default}, err
			},
			Validate:   decodeStrict[config.PromptSegment],
			Refs:       map[string]string{"profileId": AgentProfileSourceName, "harness": HarnessSourceName},
			Archive:    "disabled",
			HasDefault: true,
			Now:        now,
		},
		themeCollection(dir, now),
		tweakCollection(dir, now),
	}
}

// rolesOf lists every role: the standard roles, the roles with a nudge and
// the roles any profile names, each with its nudge (zero when it has none).
func rolesOf(cat config.AgentProfileCatalog) map[string]config.StepNudge {
	out := map[string]config.StepNudge{}
	for _, r := range config.Roles {
		out[r] = cat.RoleNudges[r]
	}
	for r, n := range cat.RoleNudges {
		out[r] = n
	}
	for _, p := range cat.Profiles {
		if p.Role != "" {
			out[p.Role] = cat.RoleNudges[p.Role]
		}
	}
	return out
}

// CollectionNamed returns the collection named name over dir, if there is one.
func CollectionNamed(dir, name string, now func() time.Time) (Collection, bool) {
	for _, c := range Collections(dir, now) {
		if c.Name == name {
			return c, true
		}
	}
	return Collection{}, false
}
