package app

import (
	"ofam.dev/matomeru/internal/configsources"
	"ofam.dev/matomeru/internal/dbsource"
)

// registerDatabaseSources serves the opened SQLite files (database records)
// as db.table, db.column and db.row records, and installs the db.row writer
// on the writer registry, so a row edit made anywhere (record page, CLI,
// MCP) writes the file and undo writes it back.
func (a *App) registerDatabaseSources(writers *configsources.Registry) {
	src := &dbsource.Source{Store: a.Store, Settings: a.databaseSettings}
	for _, name := range []string{dbsource.SourceTables, dbsource.SourceColumns, dbsource.SourceRows} {
		a.RegisterRecordSource(name, src)
	}
	if writers != nil {
		writers.Register(dbsource.SourceRows, dbsource.RowWriter{Source: src})
	}
}

// databaseSettings are the database.* settings as they are now.
func (a *App) databaseSettings() dbsource.Settings {
	if a.cfg == nil || a.cfg.Settings == nil {
		return dbsource.Settings{OwnReadOnly: true}
	}
	return dbsource.SettingsFrom(a.cfg.Settings.Int, a.cfg.Settings.Bool)
}
