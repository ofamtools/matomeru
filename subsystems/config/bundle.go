package config

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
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
		spec := s.tables[kind].specForFiles()
		next, err := newKindTable(spec)
		if err != nil {
			return err
		}
		next.Lay(bundles[kind])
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
	if err := s.readBundles(kindFiles, "defaults/nouns/*.json", rows); err != nil {
		return nil, err
	}
	if dir := s.Dir(); dir != "" {
		if err := s.readBundles(os.DirFS(dir), "nouns/*.json", rows); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func (s *engine) readBundles(source fs.FS, pattern string, rows map[string][]values.Map) error {
	names, err := fs.Glob(source, pattern)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	for _, name := range names {
		b, err := fs.ReadFile(source, name)
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}
		if err := s.readNounBundle(name, b, rows); err != nil {
			return err
		}
	}
	return nil
}

func (s *engine) readNounBundle(name string, b []byte, rows map[string][]values.Map) error {
	var noun values.Map
	if err := json.Unmarshal(b, &noun); err != nil {
		return fmt.Errorf("config: %s: %w", name, err)
	}
	if noun == nil {
		return fmt.Errorf("config: %s: expected a noun object", name)
	}
	kind := setFallback(noun, "kind", strings.TrimSuffix(path.Base(name), ".json"))

	for _, section := range bundleSections {
		entries := noun[section.property]
		delete(noun, section.property)
		if entries == nil {
			continue
		}
		list, ok := entries.([]any)
		if !ok {
			return fmt.Errorf("config: %s: %s must be an array", name, section.property)
		}
		for i, entry := range list {
			row, ok := entry.(values.Map)
			if !ok {
				return fmt.Errorf("config: %s: %s[%d] must be an object", name, section.property, i)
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
				return fmt.Errorf("config: %s: %s[%d] needs its %s", name, section.property, i, spec.IDField)
			}
			rows[section.kind] = append(rows[section.kind], row)
		}
	}

	theme := noun["theme"]
	delete(noun, "theme")
	if theme != nil {
		row, ok := theme.(values.Map)
		if !ok {
			return fmt.Errorf("config: %s: theme must be an object", name)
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
