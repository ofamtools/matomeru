package data

import (
	"io/fs"
)

// ConfigDefaultFiles exposes the exact packaged schema/presentation support
// data for configuration inspection and export.
func ConfigDefaultFiles() (map[string][]byte, error) {
	out := map[string][]byte{"budget_defaults.json": budgetDefaultsJSON, "universal_status_columns.json": universalStatusColumnsJSON}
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
