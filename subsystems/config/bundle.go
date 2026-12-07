package config

import (
	"fmt"
	"path/filepath"
	"strings"

	"ofam.dev/matomeru/subsystems/catalog"
	"ofam.dev/matomeru/subsystems/values"
)

// readLayers stages the built-in, bundled, and separate file layers before
// publishing any of them. Rebuilding the defaults removes rows from bundles
// that were edited or deleted since the previous read.
func (s *engine) readLayers() error {
	bundles, err := s.readNounBundles()
	if err != nil {
		return err
	}
	staged := make([]*KindTable, 0, len(s.kinds))
	for _, kind := range s.kinds {
		current := s.tables[kind]
		spec := current.specForFiles()
		next := current
		if s.Dir() != "" {
			next, err = newKindTable(spec)
			if err != nil {
				return err
			}
			next.Lay(bundles[kind])
		}
		overrides, err := s.files.ReadOverrides(spec)
		if err != nil {
			return err
		}
		next.ReplaceOverrides(overrides)
		if kind == "binding" {
			next.OrderOverridesLast()
		}
		staged = append(staged, next)
	}
	for _, next := range staged {
		s.tables[next.Kind()].ReplaceFrom(next)
	}
	return nil
}

type bundleSection struct {
	property string
	kind     string
	scope    string
}

var bundleSections = [...]bundleSection{
	{property: "verbs", kind: "verb"},
	{property: "bindings", kind: "binding", scope: "nounKind"},
	{property: "pages", kind: "page"},
	{property: "routes", kind: "route", scope: "subjectKind"},
}

// readNounBundles decodes each noun bundle into the ordinary config records
// that the file tables already know how to merge.
func (s *engine) readNounBundles() (map[string][]values.Map, error) {
	rows := map[string][]values.Map{}
	if s.Dir() == "" {
		return rows, nil
	}
	paths, err := filepath.Glob(filepath.Join(s.Dir(), "nouns", "*.json"))
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	for _, path := range paths {
		if err := s.readNounBundle(path, rows); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func (s *engine) readNounBundle(path string, rows map[string][]values.Map) error {
	var noun values.Map
	if err := readFile(path, &noun); err != nil {
		return err
	}
	if noun == nil {
		return fmt.Errorf("config: %s: expected a noun object", path)
	}
	kind := setFallback(noun, "kind", strings.TrimSuffix(filepath.Base(path), ".json"))

	for _, section := range bundleSections {
		entries := noun[section.property]
		delete(noun, section.property)
		if entries == nil {
			continue
		}
		list, ok := entries.([]any)
		if !ok {
			return fmt.Errorf("config: %s: %s must be an array", path, section.property)
		}
		for i, entry := range list {
			row, ok := entry.(values.Map)
			if !ok {
				return fmt.Errorf("config: %s: %s[%d] must be an object", path, section.property, i)
			}
			if section.scope != "" {
				setFallback(row, section.scope, kind)
			}
			if section.kind == "verb" {
				if method := values.Args(row).String("method", ""); method != "" {
					setFallback(row, "id", kind+"."+method)
				}
			}
			spec := s.tables[section.kind].specForFiles()
			if fileRecordID(spec, row) == "" {
				return fmt.Errorf("config: %s: %s[%d] needs its %s", path, section.property, i, spec.IDField)
			}
			rows[section.kind] = append(rows[section.kind], row)
		}
	}

	theme := noun["theme"]
	delete(noun, "theme")
	if theme != nil {
		row, ok := theme.(values.Map)
		if !ok {
			return fmt.Errorf("config: %s: theme must be an object", path)
		}
		setFallback(row, "name", kind)
		rows["theme"] = append(rows["theme"], row)
	}
	rows["noun"] = append(rows["noun"], noun)
	return nil
}

func setFallback(row values.Map, field, fallback string) string {
	if value := values.Args(row).String(field, ""); value != "" {
		return value
	}
	row[field] = fallback
	return fallback
}

// fileRecordID uses the same default identity as the catalog for a binding
// described by its key slot. This also lets a separate override name only
// the slot and the property it changes, such as unbind.
func fileRecordID(spec kindSpec, row values.Map) string {
	if id := recordID(spec, row); id != "" || spec.Kind != "binding" {
		return id
	}
	a := values.Args(row)
	rule := values.BindingRule{
		NounKind: a.String("nounKind", ""),
		Mode:     a.String("mode", ""),
		Keys:     a.Strings("keys"),
		Class:    a.String("class", ""),
		Capture:  a.Bool("capture", false),
	}
	if rule.NounKind == "" || (len(rule.Keys) == 0 && rule.Class == "") {
		return ""
	}
	id := catalog.RuleID(rule)
	row[spec.IDField] = id
	return id
}
