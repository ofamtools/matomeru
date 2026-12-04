package app

import (
	"encoding/json"
	"io/fs"

	"ofam.dev/matomeru/contextitems"
	"ofam.dev/matomeru/data"
	catalogs "ofam.dev/matomeru/defaults/catalogs"
	pages "ofam.dev/matomeru/defaults/pages"
	routes "ofam.dev/matomeru/defaults/routes"
	settingsdefaults "ofam.dev/matomeru/defaults/settings"
	verbs "ofam.dev/matomeru/defaults/verbs"
	"ofam.dev/matomeru/handlers"
	"ofam.dev/matomeru/harness"
	cfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/config"
)

// NewConfigAccess exposes the original packaged files and serializes remaining
// legacy Go defaults directly from their runtime providers. Both CLI and MCP
// use this composition root; no default values are copied into the exporter.
func NewConfigAccess() (*cfg.ConfigAccess, error) {
	files, err := data.ConfigDefaultFiles()
	if err != nil {
		return nil, err
	}
	for prefix, source := range map[string]fs.FS{
		"": bindingFiles, "catalogs": catalogs.Files, "pages": pages.Files,
		"routes": routes.Files, "settings": settingsdefaults.Files, "verbs": verbs.Files,
	} {
		if err := cfg.AddConfigFiles(files, source, prefix); err != nil {
			return nil, err
		}
	}
	files["harnesses.json"] = harness.DefaultJSON()
	files["context_rules.json"] = contextitems.DefaultJSON()
	files["theme_tokens.json"] = defaultThemeTokens
	defaults := DefaultSettings()
	settings, err := config.LoadSettings(nil, defaults)
	if err != nil {
		return nil, err
	}
	projection := &App{cfg: &ConfigController{Settings: settings}}
	theme := projection.theme()
	for name, value := range map[string]any{
		"bindings.json": DefaultBindings(), "modes.json": Modes(), "settings.json": defaults,
		"pane_style_rules.json": defaults[setPaneStyleRules],
		"themes.json":           theme, "handlers.json": handlers.DefaultRules(), "actions.json": []any{},
		"agent_profiles.json": cfg.DefaultAgentProfileCatalog(), "prompt_segments.json": cfg.DefaultPromptSegmentCatalog(),
	} {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		files[name] = raw
	}
	return cfg.NewConfigAccess(files)
}
