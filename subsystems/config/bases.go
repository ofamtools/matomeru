package config

import (
	"encoding/json"
	"fmt"
	"io/fs"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/defaults/routes"
	"ofam.dev/matomeru/subsystems/catalog"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/ui"
	"ofam.dev/matomeru/subsystems/values"
)

// baseLayers are the readers of the built-in data a kind's "base" names:
// each answers its records as plain property maps.
var baseLayers = map[string]func() ([]values.Map, error){
	"data.nouns":        nounBase,
	"ui.pages":          func() ([]values.Map, error) { return fileRecords(ui.PageFiles(), "*.json") },
	"records.hierarchy": hierarchyBase,
	"catalog.verbs":     verbBase,
	"catalog.bindings":  bindingBase,
	"defaults.routes":   func() ([]values.Map, error) { return fileRecords(routes.Files, "*.json") },
	"config.routes":     func() ([]values.Map, error) { return fileRecords(kindFiles, "defaults/routes.json") },
	"config.themes":     func() ([]values.Map, error) { return fileRecords(kindFiles, "defaults/themes.json") },
	"config.settings":   func() ([]values.Map, error) { return fileRecords(kindFiles, "defaults/settings.json") },
}

func baseLayer(name string) ([]values.Map, error) {
	read, ok := baseLayers[name]
	if !ok {
		return nil, fmt.Errorf("no base layer %q", name)
	}
	return read()
}

// asMaps gives each row its JSON form: every property it has, as a map.
func asMaps[T any](rows []T) ([]values.Map, error) {
	b, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	var out []values.Map
	return out, json.Unmarshal(b, &out)
}

func nounBase() ([]values.Map, error) {
	schemas, err := data.EmbeddedSchemas()
	if err != nil {
		return nil, err
	}
	return asMaps(schemas)
}

// hierarchyBase reads each noun's parent, refs and paths.
func hierarchyBase() ([]values.Map, error) {
	var out []values.Map
	return out, json.Unmarshal(records.DefaultHierarchy(), &out)
}

func verbBase() ([]values.Map, error) {
	verbs, err := catalog.DefaultVerbs()
	if err != nil {
		return nil, err
	}
	return asMaps(verbs)
}

// bindingBase gives each default rule the id the catalog knows it by.
func bindingBase() ([]values.Map, error) {
	rules, err := catalog.DefaultBindings()
	if err != nil {
		return nil, err
	}
	rows, err := asMaps(rules)
	for i, rule := range rules {
		if err == nil {
			rows[i]["id"] = catalog.RuleID(rule)
		}
	}
	return rows, err
}

// fileRecords reads the files of fsys matching pattern: each a JSON array
// of records or one record.
func fileRecords(fsys fs.FS, pattern string) ([]values.Map, error) {
	names, err := fs.Glob(fsys, pattern)
	if err != nil {
		return nil, err
	}
	var out []values.Map
	for _, name := range names {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		rows, err := decodeJSONRecords(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, rows...)
	}
	return out, nil
}

func decodeJSONRecords(b []byte) ([]values.Map, error) {
	var rows []values.Map
	if json.Unmarshal(b, &rows) == nil {
		return rows, nil
	}
	var row values.Map
	if err := json.Unmarshal(b, &row); err != nil {
		return nil, err
	}
	return []values.Map{row}, nil
}
