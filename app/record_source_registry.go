package app

import (
	"context"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/configsources"
)

// registerRecordSources registers every record source the app serves nouns
// from: harnesses.json, the change sets, the action log, the registries
// the meta-nouns list (registerDefinitionSources) and the config-file
// collections (agent profiles, roles, prompt segments). A new source
// registers here, by the name its noun files give in recordSource. The
// config-file writers are installed on the store, so an edit of a served
// record writes its file.
func (a *App) registerRecordSources() {
	a.registerHarnessSource()
	a.registerChangeSource()
	a.registerActionSource()
	a.registerDefinitionSources()
	a.registerConfigCollections()
	writers := configsources.Install(a.Store, a.opts.ConfigDir).WithSettingDefaults(settingDefault).
		OnDefinitionWrite(a.definitionWritten)
	a.installNodeBase(writers)
	a.registerDatabaseSources(writers)
	a.registerRegisterWriter(writers)
}

// settingDefault is a setting's bundled default (defaults/settings).
func settingDefault(name string) any { return DefaultSettings()[name] }

// registerConfigCollections serves each config-file collection
// (configsources.Collections) as the records of the noun it names.
func (a *App) registerConfigCollections() {
	if a.opts.ConfigDir == "" {
		return
	}
	for _, c := range configsources.Collections(a.opts.ConfigDir, time.Now) {
		a.RegisterRecordSource(c.Name, RecordSourceFuncs{
			List: func(_ context.Context, kind string) ([]data.Record, error) { return c.Records(kind) },
			Rev:  func(string) int64 { return c.Revision() },
		})
	}
}
