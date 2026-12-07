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

// KindFileStore reads and writes overrides in a config directory. When the
// directory is empty, changes stay in memory.
type KindFileStore struct {
	dir string
}

func newKindFileStore(dir string) KindFileStore { return KindFileStore{dir: dir} }

// Dir returns the config directory.
func (f KindFileStore) Dir() string { return f.dir }

// WriteOverrides writes the kind's file or just the changed record's file.
func (f KindFileStore) WriteOverrides(spec kindSpec, overrides map[string]values.Map, id, oldID string) error {
	if f.dir == "" {
		return nil
	}
	if spec.Dir == "" {
		return f.writeFileKind(spec, overrides)
	}
	return f.writeDirKind(spec, overrides[id], id, oldID)
}

func (f KindFileStore) writeFileKind(spec kindSpec, overrides map[string]values.Map) error {
	rows := make([]values.Map, 0, len(overrides))
	for _, key := range slices.Sorted(maps.Keys(overrides)) {
		rows = append(rows, overrides[key])
	}
	return writeJSON(filepath.Join(f.dir, spec.File), rows)
}

func (f KindFileStore) writeDirKind(spec kindSpec, row values.Map, id, oldID string) error {
	dir := filepath.Join(f.dir, spec.Dir)
	if err := writeJSON(filepath.Join(dir, id+".json"), row); err != nil {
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
		overrides, err := s.files.ReadOverrides(t.specForFiles())
		if err != nil {
			return err
		}
		t.ReplaceOverrides(overrides)
	}
	return nil
}

// ReadOverrides reads a kind's user records from the config directory.
func (f KindFileStore) ReadOverrides(spec kindSpec) (map[string]values.Map, error) {
	if f.dir == "" {
		return map[string]values.Map{}, nil
	}
	if spec.Dir == "" {
		return f.readFileKind(spec)
	}
	return f.readDirKind(spec)
}

func (f KindFileStore) readFileKind(spec kindSpec) (map[string]values.Map, error) {
	rows, err := readRows(filepath.Join(f.dir, spec.File))
	out := make(map[string]values.Map, len(rows))
	for _, row := range rows {
		if id := recordID(spec, row); id != "" {
			out[id] = row
		}
	}
	return out, err
}

func (f KindFileStore) readDirKind(spec kindSpec) (map[string]values.Map, error) {
	paths, err := filepath.Glob(filepath.Join(f.dir, spec.Dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	out := make(map[string]values.Map, len(paths))
	for _, path := range paths {
		row, err := readOverride(spec, path)
		if err != nil {
			return nil, err
		}
		out[recordID(spec, row)] = row
	}
	return out, nil
}

func readOverride(spec kindSpec, path string) (values.Map, error) {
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
	return row, nil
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
