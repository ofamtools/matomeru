package app

// The package's tests were written against the noun picker on g n; the
// Explorer tests ask for explorer.gnOpens=page themselves.
func init() { testSettingDefaults = map[string]any{SetExplorerGnOpens: "picker"} }
