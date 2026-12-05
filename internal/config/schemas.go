package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"ofam.dev/matomeru/data"
	oconfig "ofam.dev/ochazuke/config"
)

const schemasFileName = "schemas.json"

type CustomFieldSpec = data.FieldSpec
type CustomStatusColSpec = data.StatusColumn

// CustomNounSpec is a noun in schemas.json. It is data.Schema itself, so a
// user noun has every property a built-in noun file (data/nouns/*.json) has
// and goes through the same validate and normalize steps.
type CustomNounSpec = data.Schema

type SchemaOverlayFile struct {
	Nouns []CustomNounSpec `json:"nouns,omitempty"`
	// Override changes keys of a built-in or extension noun by kind (its
	// title, icon, relations, fields...), spelled as a noun file spells them;
	// a key here replaces the noun's own. Editing such a noun's record writes
	// it (configsources.Nouns).
	Override map[string]map[string]any    `json:"override,omitempty"`
	Extend   map[string][]CustomFieldSpec `json:"extend,omitempty"`
	// FieldOrder overrides a registered noun's field order by kind: the
	// record page, the edit form and the index's default columns follow it.
	FieldOrder map[string][]string `json:"fieldOrder,omitempty"`
}

// LoadSchemas reads schemas.json. An absent file yields an empty overlay.
func LoadSchemas(dir string) (SchemaOverlayFile, error) {
	raw, err := readSchemas(dir)
	if err != nil {
		return SchemaOverlayFile{}, err
	}
	return decodeSchemas(raw)
}

func readSchemas(dir string) ([]byte, error) {
	if dir == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, schemasFileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

func decodeSchemas(raw []byte) (SchemaOverlayFile, error) {
	var cfg SchemaOverlayFile
	if raw == nil {
		return cfg, nil
	}
	dec := json.NewDecoder(bytes.NewReader(oconfig.StripJSONC(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return cfg, errors.New("expected one schema overlay object")
	}
	return cfg, validateSchemas(cfg)
}

// ValidateSchemas reports structural errors. The registry checks collisions
// with registered nouns and fields when an overlay is applied.
func ValidateSchemas(cfg SchemaOverlayFile) []string {
	var problems []string
	fields := make(map[string]map[string]bool)
	for _, noun := range cfg.Nouns {
		if strings.TrimSpace(noun.Kind) == "" {
			problems = append(problems, "custom noun kind is empty")
			continue
		}
		if fields[noun.Kind] != nil {
			problems = append(problems, fmt.Sprintf("duplicate custom noun %q", noun.Kind))
			continue
		}
		names := make(map[string]bool)
		fields[noun.Kind] = names
		problems = append(problems, data.ValidateSchemaFields(noun.Kind, names, noun.Fields)...)
		problems = append(problems, data.ValidateStatusColumns(noun.Kind, names, noun.StatusColumns)...)
	}
	for _, kind := range slices.Sorted(maps.Keys(cfg.Extend)) {
		if strings.TrimSpace(kind) == "" {
			problems = append(problems, "extension noun kind is empty")
			continue
		}
		names := fields[kind]
		if names == nil {
			names = make(map[string]bool)
		}
		problems = append(problems, data.ValidateSchemaFields(kind, names, cfg.Extend[kind])...)
	}
	for _, kind := range slices.Sorted(maps.Keys(cfg.FieldOrder)) {
		if strings.TrimSpace(kind) == "" {
			problems = append(problems, "field order noun kind is empty")
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(cfg.Override)) {
		if strings.TrimSpace(kind) == "" {
			problems = append(problems, "override noun kind is empty")
		}
	}
	return problems
}

// SchemaFieldTypes lists the field types a noun may declare.
func SchemaFieldTypes() []string { return data.SchemaFieldTypes() }

func validateSchemas(cfg SchemaOverlayFile) error {
	if problems := ValidateSchemas(cfg); len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

func (cfg SchemaOverlayFile) overlay() data.SchemaOverlay {
	overlay := data.SchemaOverlay{Extend: make(map[string][]data.FieldSpec, len(cfg.Extend)), FieldOrder: cfg.FieldOrder, Override: cfg.Override}
	for kind, fields := range cfg.Extend {
		overlay.Extend[kind] = data.NormalizeSchema(data.Schema{Kind: kind, Fields: fields}).Fields
	}
	for _, noun := range cfg.Nouns {
		overlay.Nouns = append(overlay.Nouns, data.NormalizeSchema(noun))
	}
	return overlay
}

// SaveSchemas atomically replaces schemas.json with a validated JSON overlay.
func SaveSchemas(dir string, cfg SchemaOverlayFile) error {
	payload, err := encodeSchemas(cfg)
	if err != nil {
		return err
	}
	return withSchemasLock(dir, func() error { return writeSchemas(dir, payload) })
}

func encodeSchemas(cfg SchemaOverlayFile) ([]byte, error) {
	if err := validateSchemas(cfg); err != nil {
		return nil, err
	}
	payload, err := json.MarshalIndent(cfg, "", "  ")
	return append(payload, '\n'), err
}

func writeSchemas(dir string, payload []byte) error {
	tmp, err := os.CreateTemp(dir, ".schemas-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(payload)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, schemasFileName))
}

func withSchemasLock(dir string, fn func() error) error {
	if dir == "" {
		return errors.New("schemas.json needs a configuration directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".schemas.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return fn()
}

// SchemaSource keeps a registry synchronized with a schemas.json file.
type SchemaSource struct {
	dir     string
	layer   *data.SchemaOverlayLayer
	mu      sync.Mutex
	applied []byte

	statMu   sync.Mutex // RefreshIfChanged's last look at the file
	statSeen bool
	statMod  time.Time
	statSize int64
}

func NewSchemaSource(dir string, reg *data.Registry) *SchemaSource {
	return &SchemaSource{dir: dir, layer: data.NewSchemaOverlayLayer(reg)}
}

// Refresh applies changes, preserving the last valid registry on an error.
func (s *SchemaSource) Refresh() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := readSchemas(s.dir)
	if err != nil || bytes.Equal(raw, s.applied) {
		return err
	}
	cfg, err := decodeSchemas(raw)
	if err != nil {
		return err
	}
	return s.replace(cfg, raw, nil)
}

// Update reads the latest overlay under the file lock and publishes it to disk
// and the registry only after validation succeeds.
func (s *SchemaSource) Update(edit func(*SchemaOverlayFile)) error {
	return s.UpdateErr(func(cfg *SchemaOverlayFile) error {
		edit(cfg)
		return nil
	})
}

// UpdateErr is Update with an edit that can fail: an error leaves the file
// and the registry as they were.
func (s *SchemaSource) UpdateErr(edit func(*SchemaOverlayFile) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return withSchemasLock(s.dir, func() error {
		cfg, err := LoadSchemas(s.dir)
		if err != nil {
			return err
		}
		if err := edit(&cfg); err != nil {
			return err
		}
		payload, err := encodeSchemas(cfg)
		if err != nil {
			return err
		}
		return s.replace(cfg, payload, func() error { return writeSchemas(s.dir, payload) })
	})
}

func (s *SchemaSource) replace(cfg SchemaOverlayFile, raw []byte, persist func() error) error {
	if err := s.layer.Replace(cfg.overlay(), persist); err != nil {
		return err
	}
	s.applied = raw
	return nil
}
