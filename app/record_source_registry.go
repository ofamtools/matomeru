package app

// registerRecordSources registers every record source the app serves nouns
// from: harnesses.json, the change sets, the action log and the registries
// the meta-nouns list (registerDefinitionSources). A new source registers
// here, by the name its noun files give in recordSource.
func (a *App) registerRecordSources() {
	a.registerHarnessSource()
	a.registerChangeSource()
	a.registerActionSource()
	a.registerDefinitionSources()
}
