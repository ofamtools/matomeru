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

// BundledCatalogFiles maps each bundled catalog's name to the file that
// declares it (defaults/catalogs/<file>): where the verbs it mounts are
// defined, so they read as built in rather than as an extension's.
func BundledCatalogFiles() map[string]string {
	paths, _ := fs.Glob(catalogs.Files, "*.json")
	out := make(map[string]string, len(paths))
	for _, path := range paths {
		raw, err := catalogs.Files.ReadFile(path)
		if err != nil {
			continue
		}
		var head struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &head) == nil && head.Name != "" {
			out[head.Name] = "defaults/catalogs/" + path
		}
	}
	return out
}
