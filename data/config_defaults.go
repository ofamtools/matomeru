package data

import (
	"encoding/json"
	"io/fs"
)

// ConfigDefaultFiles exposes bundled schema and presentation files and the
// budget settings projection for configuration inspection and export.
func ConfigDefaultFiles() (map[string][]byte, error) {
	budgets, contextLimits := DefaultBudgetSettings()
	budgetDefaults, err := json.Marshal(map[string][]any{
		"budgets": budgets, "contextLimits": contextLimits,
	})
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{"budget_defaults.json": budgetDefaults, "universal_status_columns.json": universalStatusColumnsJSON}
	for _, files := range []fs.FS{embeddedNouns, presentationsFS} {
		err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			raw, err := fs.ReadFile(files, name)
			if err != nil {
				return err
			}
			out[name] = raw
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
