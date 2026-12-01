package ext

import (
	"encoding/json"
	"fmt"
	"io/fs"

	"ofam.dev/matomeru/defaults/catalogs"
)

// BundledManifests returns the catalogs bundled with mtm
// (defaults/catalogs/*.json, the catalog format of an extension): the verbs
// of mtm's own record sources. A file that does not parse or validate is
// returned as an error beside the others.
func BundledManifests() ([]Manifest, []error) {
	paths, _ := fs.Glob(catalogs.Files, "*.json")
	var out []Manifest
	var errs []error
	for _, path := range paths {
		raw, err := catalogs.Files.ReadFile(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("catalog %s: %w", path, err))
			continue
		}
		var m Manifest
		if err := json.Unmarshal(raw, &m); err != nil {
			errs = append(errs, fmt.Errorf("catalog %s: %w", path, err))
			continue
		}
		if err := m.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("catalog %s: %w", path, err))
			continue
		}
		out = append(out, m)
	}
	return out, errs
}
