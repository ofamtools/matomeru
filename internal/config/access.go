package config

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"

	oconfig "ofam.dev/ochazuke/config"
)

//go:embed access_domains.json
var accessDomainsJSON []byte

// ConfigDomain describes a configuration source. Empty UserPath means the
// domain has no single-file override loader; its defaults remain fully readable.
type ConfigDomain struct {
	Aliases          []string        `json:"aliases,omitempty"`
	DropInExtensions []string        `json:"dropInExtensions,omitempty"`
	Kind             string          `json:"kind"`
	UserPath         string          `json:"userPath"`
	DropInDir        string          `json:"dropInDir,omitempty"`
	Description      string          `json:"description"`
	Patterns         []string        `json:"patterns"`
	Initial          json.RawMessage `json:"initial,omitempty"`
	CountKey         string          `json:"countKey,omitempty"`
	ValueFile        string          `json:"valueFile,omitempty"`
	CountMode        string          `json:"countMode,omitempty"`
	OverrideKeys     []string        `json:"overrideKeys,omitempty"`
}

type ConfigSource struct {
	Kind          string `json:"kind"`
	DefaultCount  int    `json:"defaultCount"`
	UserPath      string `json:"userPath"`
	DropInDir     string `json:"dropInDir,omitempty"`
	UserExists    bool   `json:"userExists"`
	OverrideCount int    `json:"overrideCount"`
	Description   string `json:"description"`
	Error         string `json:"error,omitempty"`
}

// ConfigAccess reads packaged data supplied by the composition root. It never
// opens the database or constructs a UI.
type ConfigAccess struct {
	files   map[string]json.RawMessage
	domains []ConfigDomain
}

func NewConfigAccess(files map[string][]byte) (*ConfigAccess, error) {
	a := &ConfigAccess{files: map[string]json.RawMessage{}}
	files["config_domains.json"] = accessDomainsJSON
	if err := json.Unmarshal(accessDomainsJSON, &a.domains); err != nil {
		return nil, err
	}
	for name, raw := range files {
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, oconfig.StripJSONC(raw), "", "  "); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		a.files[name] = append(pretty.Bytes(), '\n')
	}
	return a, nil
}

// AddConfigFiles copies JSON files from an embedded filesystem, preserving
// their relative names below prefix.
func AddConfigFiles(dst map[string][]byte, files fs.FS, prefix string) error {
	return fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(name) != ".json" {
			return nil
		}
		raw, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		dst[filepath.ToSlash(filepath.Join(prefix, name))] = raw
		return nil
	})
}

func (a *ConfigAccess) domain(kind string) (ConfigDomain, error) {
	for _, d := range a.domains {
		if d.Kind == kind || slices.Contains(d.Aliases, kind) {
			return d, nil
		}
	}
	return ConfigDomain{}, fmt.Errorf("unknown config kind %q", kind)
}
func (a *ConfigAccess) domainFiles(d ConfigDomain) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for name, raw := range a.files {
		for _, pattern := range d.Patterns {
			if ok, _ := filepath.Match(pattern, name); ok {
				out[name] = raw
				break
			}
		}
	}
	return out
}
func (a *ConfigAccess) Defaults(kind string) (any, error) {
	if kind == "" || kind == "all" {
		out := map[string]any{}
		for _, d := range a.domains {
			out[d.Kind], _ = a.Defaults(d.Kind)
		}
		return out, nil
	}
	d, err := a.domain(kind)
	if err != nil {
		return nil, err
	}
	if d.ValueFile != "" {
		return a.files[d.ValueFile], nil
	}
	files := a.domainFiles(d)
	if len(files) == 1 {
		for _, raw := range files {
			return raw, nil
		}
	}
	return files, nil
}
func configValueCount(raw []byte, key string) (int, error) {
	var value any
	if err := json.Unmarshal(oconfig.StripJSONC(raw), &value); err != nil {
		return 0, err
	}
	if key != "" {
		if m, ok := value.(map[string]any); ok {
			value = m[key]
		}
	}
	switch v := value.(type) {
	case []any:
		return len(v), nil
	case map[string]any:
		return len(v), nil
	case nil:
		return 0, nil
	default:
		return 1, nil
	}
}
func configOverrideCount(raw []byte, d ConfigDomain) (int, error) {
	if len(d.OverrideKeys) == 0 {
		n, err := configValueCount(raw, d.CountKey)
		if d.CountMode == "record" && err == nil {
			n = 1
		}
		return n, err
	}
	var value any
	if err := json.Unmarshal(oconfig.StripJSONC(raw), &value); err != nil {
		return 0, err
	}
	if rows, ok := value.([]any); ok {
		return len(rows), nil
	}
	total := 0
	for _, key := range d.OverrideKeys {
		n, err := configValueCount(raw, key)
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}
func configJSONPaths(dir string, extensions []string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if !entry.IsDir() && slices.Contains(extensions, ext) {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	return paths, nil
}
func (a *ConfigAccess) Sources(dir string) []ConfigSource {
	if dir == "" {
		dir = ConfigDir(nil)
	}
	out := make([]ConfigSource, 0, len(a.domains))
	for _, d := range a.domains {
		s := ConfigSource{Kind: d.Kind, Description: d.Description}
		for name, raw := range a.domainFiles(d) {
			if d.ValueFile != "" && name != d.ValueFile {
				continue
			}
			n, _ := configValueCount(raw, d.CountKey)
			if d.CountMode == "record" {
				n = 1
			}
			s.DefaultCount += n
		}
		var paths []string
		var problems []error
		if d.UserPath != "" {
			s.UserPath = filepath.Join(dir, d.UserPath)
			if _, err := os.Stat(s.UserPath); err == nil {
				s.UserExists = true
				paths = append(paths, s.UserPath)
			} else if !errors.Is(err, os.ErrNotExist) {
				problems = append(problems, err)
			}
		}
		if d.DropInDir != "" {
			s.DropInDir = filepath.Join(dir, d.DropInDir)
			more, err := configJSONPaths(s.DropInDir, d.DropInExtensions)
			paths = append(paths, more...)
			s.UserExists = s.UserExists || len(more) > 0
			problems = append(problems, err)
		}
		for _, path := range paths {
			raw, err := os.ReadFile(path)
			if err == nil {
				var n int
				n, err = configOverrideCount(raw, d)
				s.OverrideCount += n
			}
			if err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", path, err))
			}
		}
		if err := errors.Join(problems...); err != nil {
			s.Error = err.Error()
		}
		out = append(out, s)
	}
	return out
}

func (a *ConfigAccess) OverridePath(dir, kind string) (string, error) {
	d, err := a.domain(kind)
	if err != nil {
		return "", err
	}
	if d.UserPath == "" {
		return "", fmt.Errorf("%s has no single-file override; %s", kind, d.Description)
	}
	if dir == "" {
		dir = ConfigDir(nil)
	}
	return filepath.Join(dir, d.UserPath), nil
}
func (a *ConfigAccess) EnsureOverride(dir, kind string) (string, error) {
	path, err := a.OverridePath(dir, kind)
	if err != nil {
		return "", err
	}
	d, _ := a.domain(kind)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	_, writeErr := file.Write(append(append([]byte(nil), d.Initial...), '\n'))
	return path, errors.Join(writeErr, file.Close())
}

type ConfigManifest struct {
	Directory string   `json:"directory"`
	Files     []string `json:"files"`
}

// Materialize publishes each complete file by rename. Existing target files
// are replaced atomically; unrelated files are untouched.
func (a *ConfigAccess) Materialize(kind, dir string) (ConfigManifest, error) {
	out := ConfigManifest{Directory: dir, Files: []string{}}
	files := map[string]json.RawMessage{}
	if kind == "" || kind == "all" {
		files = a.files
	} else {
		d, err := a.domain(kind)
		if err != nil {
			return out, err
		}
		files = a.domainFiles(d)
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return out, err
		}
		if err := writeConfigDefault(path, files[name]); err != nil {
			return out, err
		}
		out.Files = append(out.Files, name)
	}
	return out, nil
}
func writeConfigDefault(path string, raw []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".config-default-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(raw)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
