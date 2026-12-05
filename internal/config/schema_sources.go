package config

import (
	"os"
	"path/filepath"
	"time"

	"ofam.dev/matomeru/data"
)

// schemaSourceKey keys the SchemaSource of one config directory on a
// registry (data.Registry.Attached).
type schemaSourceKey struct{ dir string }

// SchemaSourceFor returns the SchemaSource of dir over reg, made on first
// use and kept on reg: every part of a process that keeps the registry in
// step with schemas.json (the app, the CLI, the noun record writer) shares
// it, so one overlay layer owns the user's nouns and a second reader never
// finds them taken. It does not read the file; Refresh does.
func SchemaSourceFor(dir string, reg *data.Registry) *SchemaSource {
	return reg.Attached(schemaSourceKey{dir: dir}, func() any { return NewSchemaSource(dir, reg) }).(*SchemaSource)
}

// Registry is the registry the source keeps in step with the file.
func (s *SchemaSource) Registry() *data.Registry { return s.layer.Registry() }

// Base is the noun kind before schemas.json changed it
// (data.SchemaOverlayLayer.Base).
func (s *SchemaSource) Base(kind string) (data.Schema, bool) { return s.layer.Base(kind) }

// Dir is the configuration directory holding schemas.json.
func (s *SchemaSource) Dir() string { return s.dir }

// RefreshIfChanged applies the file again when its size or modification
// time moved since the last look: a noun another program (the CLI, MCP over
// the daemon, another mtm) added shows without a restart. It reports
// whether the registry changed.
func (s *SchemaSource) RefreshIfChanged() (bool, error) {
	if s == nil || s.dir == "" {
		return false, nil
	}
	var mod time.Time
	var size int64 = -1
	if fi, err := os.Stat(filepath.Join(s.dir, schemasFileName)); err == nil {
		mod, size = fi.ModTime(), fi.Size()
	}
	s.statMu.Lock()
	same := s.statSeen && mod.Equal(s.statMod) && size == s.statSize
	s.statMod, s.statSize, s.statSeen = mod, size, true
	s.statMu.Unlock()
	if same {
		return false, nil
	}
	before := s.Registry().Revision()
	err := s.Refresh()
	return s.Registry().Revision() != before, err
}
