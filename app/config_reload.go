package app

import "ofam.dev/ochazuke/core"

// definitionWritten reloads the user's override files after a definition
// writer (configsources.DefinitionLayers) wrote one, on the UI goroutine:
// an edit of a setting, binding or route record is live at once, wherever
// it came from (the record page, record.prop.set, MCP).
func (a *App) definitionWritten(string) {
	a.post(func(s core.State) core.State {
		a.reloadUserConfig()
		return s
	})
}

// reloadUserConfig reads the user's settings, themes, presentations,
// bindings and routes again and applies them: the keymap is compiled again
// and the settings take effect on what is open.
func (a *App) reloadUserConfig() {
	if dir := a.opts.ConfigDir; dir != "" {
		a.loadConfig(dir)
	}
	a.nav.routing.set = nil
	if err := a.rebuildKeymap(); err != nil {
		a.warn("bindings: %v", err)
	}
	a.reloadSettings()
	a.applySettings()
}
