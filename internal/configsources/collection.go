package configsources

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/internal/configfile"
)

// Derived fields every collection record carries: they say where a record
// comes from and are never written to a file.
const (
	FieldSource    = "source"
	FieldDefinedIn = "definedIn"
	FieldOverrides = "overrides"
	FieldBuiltIn   = "builtIn"
	FieldDefault   = "default"
)

// Catalog is a collection's merged view: every served record's fields by id
// (built-ins overlaid by the user's file) and the id the file's default key
// resolves to ("" when the collection has none).
type Catalog struct {
	Records map[string]map[string]any
	Default string
}

// Collection is one id-keyed collection of a user's JSON config file (the
// "profiles" of agent_profiles.json) served as the records of one noun and
// written back field by field: a built-in id's entry holds only the fields
// that differ from the built-in, a new id adds an entry, archive sets the
// ArchiveField, and the file's "default" key names one id. Everything that
// differs between collections is data in the struct; the behaviour is one.
type Collection struct {
	Name      string // record source name and noun kind
	Path      string // the user's file
	Key       string // the file's key holding the entries by id
	DefinedIn string // where the built-ins are read from
	// Builtins is the built-in layer by id, in the file's field names.
	Builtins func() map[string]map[string]any
	// Merged reads the served catalog from Path (the loader every reader uses).
	Merged func(path string) (Catalog, error)
	// Validate checks one entry as the loader decodes it.
	Validate func(entry map[string]any) error
	// Refs names the fields served as {kind, id} references, by field.
	Refs map[string]string
	// Archive is the field archiving sets to true ("" keeps archive on the
	// store's shadow).
	Archive string
	// Whole means an entry replaces the whole built-in (a role's nudge), so
	// a new entry starts from the built-in's fields.
	Whole bool
	// HasDefault means the file's "default" key names one id of Key.
	HasDefault bool
	// DefaultPath and DefaultKey say where the default id is kept when it is
	// not the file's "default" key: another file's key (the theme in use is
	// settings.json's ui.theme). DefaultField is the served field that says
	// a record is the default ("default" when empty).
	DefaultPath  string
	DefaultKey   string
	DefaultField string
	// Objects are the fields holding an object (a theme's roles and tones):
	// an entry keeps only the keys that differ from the built-in's, and a
	// set of "field.key" writes that one key.
	Objects []string
	// Category groups the collection's CLI command ("Agents" when empty).
	Category string
	// CommandAliases are other names of the collection's CLI command
	// (`mtm tweak` for ui.tweak).
	CommandAliases []string
	// Derived are served fields the loader computes from the entry (a
	// tweak's dirty); like source and builtIn they are never written.
	Derived []string
	// Aliases are older top-level keys folded into newer ones on write
	// (newer wins per id): roleNudges -> roles.
	Aliases map[string]string
	Now     func() time.Time
}

// Records lists the served records of kind, one per catalog entry.
func (c Collection) Records(kind string) ([]data.Record, error) {
	cat, err := c.Merged(c.Path)
	if err != nil {
		return nil, err
	}
	owned, err := c.entries()
	if err != nil {
		return nil, err
	}
	builtins := c.Builtins()
	out := make([]data.Record, 0, len(cat.Records))
	for _, id := range slices.Sorted(maps.Keys(cat.Records)) {
		_, builtIn := builtins[id]
		_, overrides := owned[id]
		fields := c.served(cat.Records[id])
		fields["id"] = id
		fields[FieldBuiltIn] = builtIn
		fields[FieldOverrides] = builtIn && overrides
		fields[FieldSource], fields[FieldDefinedIn] = data.ProvenanceBuiltin, c.DefinedIn
		if !builtIn {
			fields[FieldSource], fields[FieldDefinedIn] = data.ProvenanceUserConfig, c.Path
		}
		if c.HasDefault {
			fields[c.DefaultFieldName()] = id == cat.Default
		}
		out = append(out, data.Record{Kind: kind, ID: id, Fields: fields})
	}
	return out, nil
}

// served returns a copy of fields with the reference fields as {kind, id}.
func (c Collection) served(fields map[string]any) map[string]any {
	out := maps.Clone(fields)
	if out == nil {
		out = map[string]any{}
	}
	for field, kind := range c.Refs {
		if id, ok := out[field].(string); ok && id != "" {
			out[field] = map[string]any{"kind": kind, "id": id}
		}
	}
	return out
}

// Revision moves when the user's file changes on disk.
func (c Collection) Revision() int64 {
	h := fnv.New64a()
	if info, err := os.Stat(c.Path); err == nil {
		h.Write([]byte(info.ModTime().String() + "|" + strconv.FormatInt(info.Size(), 10)))
	}
	return int64(h.Sum64())
}

// Current serves id as Records does and owns its entry of the file (plus
// "default" when the file names it).
func (c Collection) Current(kind, id string) (map[string]any, map[string]any, bool, error) {
	recs, err := c.Records(kind)
	if err != nil {
		return nil, nil, false, err
	}
	var served map[string]any
	for _, r := range recs {
		if r.ID == id {
			served = r.Fields
		}
	}
	file, err := c.readFile()
	if err != nil {
		return nil, nil, false, err
	}
	owned := maps.Clone(entryOf(c.foldedEntries(file), id))
	if owned == nil {
		owned = map[string]any{}
	}
	if c.HasDefault && c.defaultID(file) == id {
		owned[c.DefaultFieldName()] = true
	}
	return served, owned, served != nil, nil
}

// Write sets and removes fields of id's entry and saves the file with a
// dated backup. A value equal to the built-in's (absent counts as the zero
// value) is removed instead, so the entry holds only what differs; an entry
// left empty is removed.
func (c Collection) Write(_, id string, set map[string]any, unset []string) error {
	file, err := c.readFile()
	if err != nil {
		return err
	}
	before := maps.Clone(file)
	entries := c.foldedEntries(file)
	for old := range c.Aliases {
		delete(file, old)
	}
	base := c.Builtins()[id]
	entry := maps.Clone(entryOf(entries, id))
	if entry == nil {
		entry = map[string]any{}
		if c.Whole {
			maps.Copy(entry, base)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(set)) {
		if err := c.set(file, entry, base, id, k, set[k], true); err != nil {
			return err
		}
	}
	for _, k := range unset {
		if err := c.set(file, entry, base, id, k, nil, false); err != nil {
			return err
		}
	}
	if err := c.Validate(entry); err != nil {
		return fmt.Errorf("%s %s: %w", c.Name, id, err)
	}
	if len(entry) == 0 || (c.Whole && equalJSON(entry, base)) {
		delete(entries, id)
	} else {
		entries[id] = entry
	}
	if len(entries) > 0 || file[c.Key] != nil {
		file[c.Key] = entries
	}
	if pending, ok := file[pendingDefaultKey]; ok {
		delete(file, pendingDefaultKey)
		if err := c.writeDefault(id, pending.(bool)); err != nil {
			return err
		}
	}
	if equalJSON(before, file) {
		return nil // nothing in the file changed: no write, no backup
	}
	_, err = configfile.Save(c.Path, file, 0o644, now(c.Now))
	return err
}

// pendingDefaultKey carries, inside one Write, a default change kept in
// another file (DefaultPath); it is never saved.
const pendingDefaultKey = "\x00default"

// DefaultFieldName is the served field that marks the default record.
func (c Collection) DefaultFieldName() string {
	if c.DefaultField != "" {
		return c.DefaultField
	}
	return FieldDefault
}

// defaultID is the id the default names: the file's "default" key, or
// DefaultKey of DefaultPath.
func (c Collection) defaultID(file map[string]any) string {
	if c.DefaultPath == "" {
		id, _ := file[FieldDefault].(string)
		return id
	}
	other := map[string]any{}
	if err := config.ReadJSONC(c.DefaultPath, &other); err != nil {
		return ""
	}
	id, _ := other[c.DefaultKey].(string)
	return id
}

// writeDefault makes id the default in DefaultPath (on), or clears the key
// when it names id (off), with a dated backup.
func (c Collection) writeDefault(id string, on bool) error {
	other := map[string]any{}
	if err := config.ReadJSONC(c.DefaultPath, &other); err != nil {
		return err
	}
	if other == nil {
		other = map[string]any{}
	}
	switch {
	case on && other[c.DefaultKey] != id:
		other[c.DefaultKey] = id
	case !on && other[c.DefaultKey] == id:
		delete(other, c.DefaultKey)
	default:
		return nil
	}
	_, err := configfile.Save(c.DefaultPath, other, 0o644, now(c.Now))
	return err
}

func (c Collection) set(file, entry, base map[string]any, id, k string, v any, has bool) error {
	switch k {
	case "id":
		return nil // the entry's key is its id
	case FieldSource, FieldDefinedIn, FieldOverrides, FieldBuiltIn:
		return fmt.Errorf("%s is derived and is not written", k)
	case c.DefaultFieldName():
		if !c.HasDefault {
			return fmt.Errorf("%s has no default", c.Name)
		}
		if c.DefaultPath != "" {
			file[pendingDefaultKey] = has && truthy(v)
			return nil
		}
		if has && truthy(v) {
			file[FieldDefault] = id
		} else if file[FieldDefault] == id {
			delete(file, FieldDefault)
		}
		return nil
	}
	if slices.Contains(c.Derived, k) {
		return fmt.Errorf("%s is derived and is not written", k)
	}
	if field, key, ok := c.objectKey(k); ok {
		return c.setObjectKey(entry, base, field, key, v, has)
	}
	if slices.Contains(c.Objects, k) {
		return c.setObject(entry, base, k, v, has)
	}
	v = refID(v)
	baseValue, inBase := base[k]
	switch {
	case !has:
		delete(entry, k)
	case !c.Whole && (inBase && equalJSON(v, baseValue) || !inBase && isZero(v)):
		delete(entry, k)
	default:
		entry[k] = v
	}
	return nil
}

// readFile reads the user's file as a JSON object (JSONC allowed); a
// missing file is an empty object.
func (c Collection) readFile() (map[string]any, error) {
	file := map[string]any{}
	if err := config.ReadJSONC(c.Path, &file); err != nil {
		return nil, err
	}
	if file == nil {
		file = map[string]any{}
	}
	return file, nil
}

func (c Collection) entries() (map[string]map[string]any, error) {
	file, err := c.readFile()
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for id, v := range c.foldedEntries(file) {
		if m, ok := v.(map[string]any); ok {
			out[id] = m
		}
	}
	return out, nil
}

// foldedEntries returns the file's entries under Key with every alias
// key's entries under them (the newer key wins per id).
func (c Collection) foldedEntries(file map[string]any) map[string]any {
	out := map[string]any{}
	for old, key := range c.Aliases {
		if key != c.Key {
			continue
		}
		if m, ok := file[old].(map[string]any); ok {
			maps.Copy(out, m)
		}
	}
	if m, ok := file[c.Key].(map[string]any); ok {
		maps.Copy(out, m)
	}
	return out
}

func entryOf(entries map[string]any, id string) map[string]any {
	m, _ := entries[id].(map[string]any)
	return m
}

// decodeStrict checks entry against T the way a loader decodes it, with
// unknown fields refused.
func decodeStrict[T any](entry map[string]any) error {
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var v T
	return dec.Decode(&v)
}

// jsonMap is v's JSON object form.
func jsonMap(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	return out, json.Unmarshal(raw, &out)
}

// jsonMaps turns each value of m into its JSON object form, by key.
func jsonMaps[T any](m map[string]T, drop ...string) map[string]map[string]any {
	out := make(map[string]map[string]any, len(m))
	for id, v := range m {
		fields, err := jsonMap(v)
		if err != nil {
			continue
		}
		for _, k := range drop {
			delete(fields, k)
		}
		out[id] = fields
	}
	return out
}

// refID is the id of a {kind, id} reference value; any other value as is.
func refID(v any) any {
	if m, ok := v.(map[string]any); ok {
		if id, ok := m["id"].(string); ok {
			if _, hasKind := m["kind"]; hasKind {
				return id
			}
		}
	}
	return v
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		b, _ := strconv.ParseBool(x)
		return b
	}
	return false
}

func isZero(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	case float64:
		return x == 0
	case int:
		return x == 0
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

func equalJSON(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

func now(f func() time.Time) time.Time {
	if f == nil {
		return time.Now()
	}
	return f()
}

// ArchiveField is the collection's Archive field.
func (c Collection) ArchiveField(string) string { return c.Archive }

// objectKey splits "field.key" of an Objects field.
func (c Collection) objectKey(k string) (string, string, bool) {
	for _, field := range c.Objects {
		if key, ok := strings.CutPrefix(k, field+"."); ok && key != "" {
			return field, key, true
		}
	}
	return "", "", false
}

// setObject writes an Objects field: the entry keeps the keys of v that
// differ from the built-in's (a key the built-in has and v leaves out is
// kept as the built-in has it; unset removes every key the entry holds).
func (c Collection) setObject(entry, base map[string]any, field string, v any, has bool) error {
	if !has || v == nil {
		delete(entry, field)
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("%s takes an object", field)
	}
	delete(entry, field)
	for _, key := range slices.Sorted(maps.Keys(m)) {
		if err := c.setObjectKey(entry, base, field, key, m[key], true); err != nil {
			return err
		}
	}
	return nil
}

// setObjectKey writes one key of an Objects field: a value equal to the
// built-in's (or unset) removes the key from the entry, an object left empty
// is removed.
func (c Collection) setObjectKey(entry, base map[string]any, field, key string, v any, has bool) error {
	obj, _ := entry[field].(map[string]any)
	obj = maps.Clone(obj)
	if obj == nil {
		obj = map[string]any{}
	}
	baseObj, _ := base[field].(map[string]any)
	baseValue, inBase := baseObj[key]
	if !has || v == nil || (inBase && equalJSON(v, baseValue)) {
		delete(obj, key)
	} else {
		obj[key] = v
	}
	if len(obj) == 0 {
		delete(entry, field)
	} else {
		entry[field] = obj
	}
	return nil
}
