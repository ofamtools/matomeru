package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

// persist writes the user's file of t with overrides: the kind's one file of
// every override, or (for a directory kind) the one file of record id,
// removing the file of oldID when the record moved. s.mu is held.
func (s *engine) persist(t *table, overrides map[string]values.Map, id, oldID string) error {
	if s.dir == "" {
		return nil
	}
	if t.spec.Dir == "" {
		rows := make([]values.Map, 0, len(overrides))
		for _, key := range slices.Sorted(maps.Keys(overrides)) {
			rows = append(rows, overrides[key])
		}
		return writeJSON(filepath.Join(s.dir, t.spec.File), rows)
	}
	dir := filepath.Join(s.dir, t.spec.Dir)
	if err := writeJSON(filepath.Join(dir, id+".json"), overrides[id]); err != nil {
		return err
	}
	if oldID != "" && oldID != id {
		if err := os.Remove(filepath.Join(dir, oldID+".json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("config: %w", err)
		}
	}
	return nil
}

// writeJSON writes v to path atomically: a .tmp file renamed over path.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("config: %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	return nil
}

// readAll reads every kind's user files into its overrides. s.mu is held
// (or s is not yet shared).
func (s *engine) readAll() error {
	for _, kind := range s.kinds {
		t := s.tables[kind]
		overrides, err := s.readKind(t.spec)
		if err != nil {
			return err
		}
		t.overrides = overrides
	}
	return nil
}

// readKind reads one kind's user records from the config directory.
func (s *engine) readKind(spec kindSpec) (map[string]values.Map, error) {
	out := map[string]values.Map{}
	if s.dir == "" {
		return out, nil
	}
	if spec.Dir == "" {
		rows, err := readRows(filepath.Join(s.dir, spec.File))
		for _, row := range rows {
			if id := recordID(spec, row); id != "" {
				out[id] = row
			}
		}
		return out, err
	}
	paths, err := filepath.Glob(filepath.Join(s.dir, spec.Dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	for _, path := range paths {
		var row values.Map
		if err := readFile(path, &row); err != nil {
			return nil, err
		}
		if row == nil {
			row = values.Map{}
		}
		if recordID(spec, row) == "" {
			row[spec.IDField] = strings.TrimSuffix(filepath.Base(path), ".json")
		}
		out[recordID(spec, row)] = row
	}
	return out, nil
}

// readRows reads a JSON array of records; a missing file holds none.
func readRows(path string) ([]values.Map, error) {
	var rows []values.Map
	err := readFile(path, &rows)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return rows, err
}

func readFile(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("config: %s: %w", path, err)
	}
	return nil
}
