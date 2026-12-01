package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// The writers below change the user's harnesses.json (a FileConfig) one
// atomic step at a time; SaveWithBackup writes the result. Each one works
// on any ID: an ID nothing defines yet becomes a new user entry.

// userEntry returns id's entry in cfg, or a new one named id.
func userEntry(cfg *FileConfig, id string) HarnessConfig {
	if h, ok := normalizedUserConfig(*cfg)[id]; ok {
		return h
	}
	return HarnessConfig{Name: id}
}

func putUserEntry(cfg *FileConfig, h HarnessConfig) {
	if cfg.Harnesses == nil {
		cfg.Harnesses = map[string]HarnessConfig{}
	}
	for k, old := range cfg.Harnesses {
		if normalizeID(k) == h.Name || normalizeID(old.Name) == h.Name {
			delete(cfg.Harnesses, k)
		}
	}
	cfg.Harnesses[h.Name] = h
}

func checkID(raw string) (string, error) {
	id := normalizeID(raw)
	if id == "" {
		return "", errors.New("harness: no harness id")
	}
	return id, nil
}

// Edit sets field (a harnesses.json entry key such as "command", "label",
// "modelFlag") of id's user entry to value. value is read as JSON when it
// parses (["claude", "--x"], true, 300), else as text; an empty value
// removes the field, so the built-in value shows again.
func Edit(cfg *FileConfig, id, field, value string) error {
	id, err := checkID(id)
	if err != nil {
		return err
	}
	field = strings.TrimSpace(field)
	if field == "" || field == "name" {
		return fmt.Errorf("harness: field %q cannot be edited", field)
	}
	raw, err := json.Marshal(userEntry(cfg, id))
	if err != nil {
		return err
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if strings.TrimSpace(value) == "" {
		delete(fields, field)
	} else {
		var v any
		if json.Unmarshal([]byte(value), &v) != nil {
			v = value
		}
		fields[field] = v
	}
	raw, err = json.Marshal(fields)
	if err != nil {
		return err
	}
	var h HarnessConfig
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&h); err != nil {
		return fmt.Errorf("harness: %s: %w", field, err)
	}
	h.Name = id
	putUserEntry(cfg, h)
	return nil
}

// SetDefault makes id the default harness.
func SetDefault(cfg *FileConfig, id string) error {
	id, err := checkID(id)
	if err != nil {
		return err
	}
	cfg.Default = id
	return nil
}

// SetDisabled disables (or enables) id.
func SetDisabled(cfg *FileConfig, id string, disabled bool) error {
	id, err := checkID(id)
	if err != nil {
		return err
	}
	h := userEntry(cfg, id)
	h.Disabled = disabled
	putUserEntry(cfg, h)
	return nil
}

// Duplicate adds a user entry newID with every field id resolves to, and
// returns newID. An empty newID is id + "-copy" (then "-copy-2", ...).
func Duplicate(cfg *FileConfig, id, newID string) (string, error) {
	id, err := checkID(id)
	if err != nil {
		return "", err
	}
	defaults := DefaultConfigs()
	user := normalizedUserConfig(*cfg)
	taken := func(x string) bool {
		_, d := defaults[x]
		_, u := user[x]
		return d || u
	}
	newID = normalizeID(newID)
	if newID == "" {
		newID = id + "-copy"
		for n := 2; taken(newID); n++ {
			newID = fmt.Sprintf("%s-copy-%d", id, n)
		}
	}
	base, ok := defaults[id]
	if !ok {
		if alias := aliasID(id); alias != "" {
			base = defaults[alias]
		}
	}
	h := overlayConfig(base, user[id], newID)
	h.AliasOf = ""
	h.Disabled = false
	putUserEntry(cfg, h)
	return newID, nil
}

// BackupPath is the dated copy SaveWithBackup keeps of path.
func BackupPath(path string, now time.Time) string {
	return path + ".bak-" + now.Format("2006-01-02")
}

// SaveWithBackup copies the current file at path to BackupPath (once a
// day: the first copy of the day is kept) and then writes cfg to path. It
// returns the backup's path, or "" when there was no file to copy.
func SaveWithBackup(path string, cfg FileConfig, now time.Time) (string, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultConfigPath()
	}
	backup := ""
	if src, err := os.Open(path); err == nil {
		backup = BackupPath(path, now)
		err = copyIfAbsent(src, backup)
		_ = src.Close()
		if err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return backup, SaveFile(path, cfg)
}

func copyIfAbsent(src io.Reader, dst string) error {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
