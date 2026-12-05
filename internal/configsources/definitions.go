package configsources

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/internal/configfile"
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
)

// Record source names of the registries the app serves as records whose
// user layer is an override file in the config directory (the noun files'
// recordSource).
const (
	SettingsSourceName = "registry:settings"
	BindingsSourceName = "registry:bindings"
	RoutesSourceName   = "registry:routes"
)

// The override files of those registries, in the config directory.
const (
	SettingsFile = "settings.json"
	BindingsFile = "bindings.json"
)

// Served reads a record of kind as its source serves it (no shadow laid
// over it): where a definition writer finds the built-in it starts from.
type Served func(kind, id string) (map[string]any, bool)

// Layout is how an override file holds a registry's entries. Doc is the
// file decoded as plain JSON values; every entry is spelled as the
// registry's records spell their fields.
type Layout struct {
	// Empty is the file with no entries.
	Empty func() any
	// Entries reads the file's entries by record id.
	Entries func(doc any) (map[string]map[string]any, error)
	// Put writes id's entry into doc (a nil entry removes it) and returns
	// the new doc. base is the built-in definition the entry replaces (nil
	// when there is none). doc is the writer's own copy.
	Put func(doc any, id string, entry, base map[string]any) (any, error)
}

// Definitions writes the records of one registry the app serves (its
// settings, its bindings, its routes) into the user's override file: the
// layer the registry's loader lays over the bundled defaults, which are
// never written. Everything that differs between registries is data in the
// struct (the file, its layout, the fields it holds, the built-in layer);
// the behaviour is one:
//
//   - an edit of a built-in writes an entry of the override file that holds
//     only what differs (Whole: the whole definition, as a row replaces the
//     built-in row);
//   - an entry equal to the built-in is removed, so writing the built-in's
//     value, unsetting the field or deleting the entry restores it;
//   - every save takes a dated backup first (configfile.Save), and an undo
//     writes the entry back as it was (the store records each write);
//   - Changed runs after each write, so a running app reloads the file.
type Definitions struct {
	Name   string // record source name
	Path   string // the user's override file
	Fields []string
	// Whole means an entry is the whole definition: a new entry starts as
	// the built-in (or the served definition), and unsetting a field
	// restores the built-in's value of it.
	Whole  bool
	Layout Layout
	// Base is the built-in definition of id ("" fields absent), read from
	// what the source serves; nil when there is none.
	Base func(id string, served map[string]any) map[string]any
	// Validate checks an entry as the registry's loader reads it.
	Validate func(entry map[string]any) error
	Served   Served
	Changed  func(source string)
	Now      func() time.Time
}

// DefinitionLayers returns the writers of the registries whose user layer
// is an override file in dir, reading what the sources serve through
// served.
func DefinitionLayers(dir string, served Served, now func() time.Time) []Definitions {
	return []Definitions{
		{
			Name: SettingsSourceName, Path: filepath.Join(dir, SettingsFile),
			Fields: []string{"value"}, Layout: valuesLayout("value"),
			Base: settingBase, Served: served, Now: now,
		},
		{
			Name: BindingsSourceName, Path: filepath.Join(dir, BindingsFile),
			Fields: bindingRecordFields, Whole: true, Layout: bindingsLayout(),
			Base: bindingBase, Validate: validBinding, Served: served, Now: now,
		},
		{
			Name: RoutesSourceName, Path: filepath.Join(dir, routes.FileName),
			Fields: routeRecordFields(), Whole: true, Layout: rowsLayout(routeID),
			Base: routeBase, Validate: validRoute, Served: served, Now: now,
		},
	}
}

// WritesField reports whether field is one the override file holds; the
// rest (what the registry derives, notes) stay on the store's shadow.
func (d Definitions) WritesField(_, field string) bool { return slices.Contains(d.Fields, field) }

// ArchiveField keeps archive on the shadow record.
func (Definitions) ArchiveField(string) string { return "" }

// Current serves id as the source does, with the override file's entry laid
// over it, and owns the file's entry.
func (d Definitions) Current(kind, id string) (map[string]any, map[string]any, bool, error) {
	_, entries, err := d.read()
	if err != nil {
		return nil, nil, false, err
	}
	raw, base := d.layers(kind, id)
	owned := maps.Clone(entries[id])
	if owned == nil {
		owned = map[string]any{}
	}
	if raw == nil && len(owned) == 0 {
		return nil, owned, false, nil
	}
	served := maps.Clone(raw)
	if served == nil {
		served = map[string]any{}
	}
	for _, f := range d.Fields {
		v, own := owned[f]
		b, inBase := base[f]
		switch {
		case own:
			served[f] = v
		case inBase:
			served[f] = b
		case d.Whole && len(owned) > 0:
			delete(served, f)
		}
	}
	return served, owned, true, nil
}

// Write sets and removes fields of id's entry and saves the file with a
// dated backup. An entry left equal to the built-in (or empty) is removed.
func (d Definitions) Write(kind, id string, set map[string]any, unset []string) error {
	doc, entries, err := d.read()
	if err != nil {
		return err
	}
	raw, base := d.layers(kind, id)
	entry := maps.Clone(entries[id])
	if entry == nil {
		entry = map[string]any{}
		if d.Whole {
			entry = d.seed(base, raw)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(set)) {
		if !d.WritesField(kind, k) {
			continue // the id, what the registry derives: never in the file
		}
		like, ok := base[k]
		if !ok {
			like = raw[k]
		}
		entry[k] = coerce(refID(set[k]), like)
	}
	for _, k := range unset {
		if b, ok := base[k]; ok && d.Whole {
			entry[k] = b
		} else {
			delete(entry, k)
		}
	}
	if !d.Whole {
		for k, v := range entry {
			if b, ok := base[k]; ok && equalJSON(normal(v), normal(b)) {
				delete(entry, k)
			}
		}
	}
	if len(entry) == 0 || (base != nil && sameDefinition(entry, base)) {
		entry = nil
	} else if d.Validate != nil {
		if err := d.Validate(entry); err != nil {
			return fmt.Errorf("%s %s: %w", d.Name, id, err)
		}
	}
	next, err := d.Layout.Put(cloneJSON(doc), id, entry, base)
	if err != nil {
		return err
	}
	if equalJSON(next, doc) {
		return nil // nothing in the file changed: no write, no backup
	}
	if _, err := configfile.Save(d.Path, next, 0o644, now(d.Now)); err != nil {
		return err
	}
	if d.Changed != nil {
		d.Changed(d.Name)
	}
	return nil
}

// read decodes the override file (JSONC allowed; a missing file is Empty)
// and its entries.
func (d Definitions) read() (any, map[string]map[string]any, error) {
	var doc any
	if err := config.ReadJSONC(d.Path, &doc); err != nil {
		return nil, nil, err
	}
	if doc == nil {
		doc = d.Layout.Empty()
	}
	entries, err := d.Layout.Entries(doc)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", filepath.Base(d.Path), err)
	}
	return doc, entries, nil
}

// layers is what the source serves for id and the built-in under it.
func (d Definitions) layers(kind, id string) (map[string]any, map[string]any) {
	var raw map[string]any
	if d.Served != nil {
		raw, _ = d.Served(kind, id)
	}
	var base map[string]any
	if d.Base != nil {
		base = d.Base(id, raw)
	}
	return raw, base
}

// seed is a whole entry's start: the built-in, else the served definition,
// in the fields the file holds.
func (d Definitions) seed(base, raw map[string]any) map[string]any {
	from := base
	if from == nil {
		from = raw
	}
	out := map[string]any{}
	for _, f := range d.Fields {
		if v, ok := from[f]; ok {
			out[f] = refID(v)
		}
	}
	return out
}

// sameDefinition reports whether entry defines what base does: the same
// fields, with references as their ids and empty values left out.
func sameDefinition(entry, base map[string]any) bool {
	return equalJSON(normalMap(entry), normalMap(base))
}

func normalMap(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if v = normal(v); !isZero(v) {
			out[k] = v
		}
	}
	return out
}

// normal is v with a {kind, id} reference as its id and numbers as JSON
// numbers.
func normal(v any) any { return cloneJSON(refID(v)) }

// coerce turns a typed-in string into the JSON type of like (the built-in's
// value): a bool, a number, a list or an object. Anything else is kept.
func coerce(v, like any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	switch like.(type) {
	case bool:
		if b, err := strconv.ParseBool(s); err == nil {
			return b
		}
	case float64, int, int64:
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	case []any, map[string]any:
		var out any
		if json.Unmarshal([]byte(s), &out) == nil {
			return out
		}
	}
	return v
}

// cloneJSON is a deep copy of a plain JSON value (through JSON).
func cloneJSON(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(raw, &out) != nil {
		return v
	}
	return out
}

// --- layouts -------------------------------------------------------------

// valuesLayout is a file object of key -> value (settings.json): an entry
// holds field, the value.
func valuesLayout(field string) Layout {
	return Layout{
		Empty: func() any { return map[string]any{} },
		Entries: func(doc any) (map[string]map[string]any, error) {
			m, ok := doc.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("want an object of key: value")
			}
			out := make(map[string]map[string]any, len(m))
			for k, v := range m {
				out[k] = map[string]any{field: v}
			}
			return out, nil
		},
		Put: func(doc any, id string, entry, _ map[string]any) (any, error) {
			m, ok := doc.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("want an object of key: value")
			}
			if v, has := entry[field]; has {
				m[id] = v
			} else {
				delete(m, id)
			}
			return m, nil
		},
	}
}

// rowsLayout is a file list of rows (routes.json) whose id each row says
// (idOf); a row is spelled as an entry is.
func rowsLayout(idOf func(row map[string]any) string) Layout {
	return Layout{
		Empty: func() any { return []any{} },
		Entries: func(doc any) (map[string]map[string]any, error) {
			rows, err := rowList(doc)
			if err != nil {
				return nil, err
			}
			out := map[string]map[string]any{}
			for _, r := range rows {
				if m, ok := r.(map[string]any); ok {
					out[idOf(m)] = m
				}
			}
			return out, nil
		},
		Put: func(doc any, id string, entry, _ map[string]any) (any, error) {
			rows, err := rowList(doc)
			if err != nil {
				return nil, err
			}
			i := slices.IndexFunc(rows, func(r any) bool { m, ok := r.(map[string]any); return ok && idOf(m) == id })
			switch {
			case entry == nil && i >= 0:
				rows = slices.Delete(rows, i, i+1)
			case entry != nil && i >= 0:
				rows[i] = entry
			case entry != nil:
				rows = append(rows, entry)
			}
			return withRows(doc, rows), nil
		},
	}
}

// rowsKey is the key of a file that wraps its rows in an object
// ({"bindings": [...]}).
const rowsKey = "bindings"

// rowList is the rows of a list file, or of its object's rows key.
func rowList(doc any) ([]any, error) {
	switch x := doc.(type) {
	case []any:
		return x, nil
	case map[string]any:
		if rows, ok := x[rowsKey].([]any); ok || x[rowsKey] == nil {
			return rows, nil
		}
	}
	return nil, fmt.Errorf("want a list of rows")
}

// withRows puts rows back where rowList found them.
func withRows(doc any, rows []any) any {
	if m, ok := doc.(map[string]any); ok {
		m[rowsKey] = rows
		return m
	}
	if rows == nil {
		rows = []any{}
	}
	return rows
}

// --- settings ------------------------------------------------------------

// settingBase is a setting's built-in value: the default the source serves.
func settingBase(_ string, served map[string]any) map[string]any {
	if v, ok := served["default"]; ok {
		return map[string]any{"value": v}
	}
	return nil
}

// --- routes --------------------------------------------------------------

// routeRecordFields are the route record's fields a routes.json row holds:
// every key of a route but where it was read from.
func routeRecordFields() []string {
	var out []string
	t := reflect.TypeFor[routes.Route]()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" && name != FieldSource && name != FieldDefinedIn {
			out = append(out, name)
		}
	}
	return out
}

// routeID is a route row's record id: <subjectKind>.<name> (routes.Route.Key).
func routeID(row map[string]any) string {
	return data.Text(row["subjectKind"]) + "." + data.Text(row["name"])
}

// routeBase is the bundled route id names (defaults/routes), as a row.
func routeBase(id string, _ map[string]any) map[string]any {
	builtin, err := routes.Embedded()
	if err != nil {
		return nil
	}
	for _, r := range builtin {
		if r.Key() == id {
			fields := r.Fields()
			delete(fields, FieldSource)
			delete(fields, FieldDefinedIn)
			return fields
		}
	}
	return nil
}

// validRoute reads entry as routes.json reads a row.
func validRoute(entry map[string]any) error {
	raw, err := json.Marshal([]any{entry})
	if err != nil {
		return err
	}
	_, err = routes.Parse(raw, routes.SourceUser, routes.FileName)
	return err
}

// --- bindings ------------------------------------------------------------

// Keys of a bindings.json row the keymap does not read: they tie the row to
// the binding record it is written as.
const (
	// BindingRowID is the id of the binding record a row is served as; a
	// row whose id names a built-in row replaces it.
	BindingRowID = "id"
	// BindingRowUnbinds names the built-in row whose key a row clears (the
	// replacement row moved to another key).
	BindingRowUnbinds = "unbinds"
)

// bindingRecordFields are the binding record's fields a row holds.
var bindingRecordFields = []string{"key", "class", "verb", "mode", "scope", "when", "as", "widget", "args", "hint",
	"unbind", "phase", "layer"}

// traitScopePrefix starts the scope of a binding that works in a trait.
const traitScopePrefix = "trait."

// BindingID is the id of a binding record: a short hash of what makes a
// row the row it is (its layer, mode, scope, keys, guard and what it runs),
// not its hint, so a note on it stays while those stay the same. A row of
// bindings.json may name its id itself (BindingRowID).
func BindingID(source string, b core.Binding) string {
	b.Hint = ""
	raw, _ := json.Marshal(b)
	h := fnv.New64a()
	h.Write([]byte(source + "\x00" + string(raw)))
	return fmt.Sprintf("%016x", h.Sum64())[:12]
}

// BindingFields are a row's fields as the binding noun names them.
func BindingFields(b core.Binding) map[string]any {
	key := strings.Join(b.Keys, " ")
	if key == "" {
		key = "‹" + b.Class + "›"
	}
	fields := map[string]any{
		"key": key, "class": b.Class, "verb": refOf("verb", b.Command), "mode": refOf("mode", b.Mode),
		"scope": b.Scope, "when": b.When, "as": b.As, "widget": b.Widget, "args": b.Args, "hint": b.Hint,
		"unbind": b.Unbind, "phase": b.Phase, "layer": b.Layer,
	}
	if name, ok := strings.CutPrefix(b.Scope, traitScopePrefix); ok {
		fields["trait"] = refOf("trait", name)
	}
	return fields
}

// BindingRow is the row a binding record's fields describe.
func BindingRow(fields map[string]any) (core.Binding, error) {
	b := core.Binding{
		Class: data.Text(fields["class"]), Command: data.Text(refID(fields["verb"])), Mode: data.Text(refID(fields["mode"])),
		Scope: data.Text(fields["scope"]), When: data.Text(fields["when"]), As: data.Text(fields["as"]),
		Hint: data.Text(fields["hint"]), Phase: data.Text(fields["phase"]),
		Widget: truthy(fields["widget"]), Unbind: truthy(fields["unbind"]),
	}
	if key := data.Text(fields["key"]); b.Class == "" && !strings.HasPrefix(key, "‹") {
		b.Keys = strings.Fields(key)
	}
	if args, ok := fields["args"].(map[string]any); ok && len(args) > 0 {
		b.Args = args
	}
	if l := fields["layer"]; l != nil && !isZero(l) {
		var layer core.Layer
		if err := remarshal(l, &layer); err != nil {
			return core.Binding{}, fmt.Errorf("layer: %w", err)
		}
		b.Layer = &layer
	}
	return b, nil
}

// BindingRowIDs reads, for each row of the bindings file at path in order,
// the record id it names (BindingRowID), "" for a row that names none.
func BindingRowIDs(path string) []string {
	var doc any
	if config.ReadJSONC(path, &doc) != nil {
		return nil
	}
	rows, err := rowList(doc)
	if err != nil {
		return nil
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		if m, ok := r.(map[string]any); ok {
			out[i] = data.Text(m[BindingRowID])
		}
	}
	return out
}

// bindingBase is the built-in row under a binding: the default the source
// serves when a row of bindings.json replaces it, else the served row of
// any layer but the user's (the user's own rows have none).
func bindingBase(_ string, served map[string]any) map[string]any {
	if m, ok := served[FieldDefault].(map[string]any); ok {
		return pickFields(m, bindingRecordFields)
	}
	if served == nil || served[FieldSource] == data.ProvenanceUserConfig {
		return nil
	}
	return pickFields(served, bindingRecordFields)
}

// validBinding reads entry as the keymap reads a row.
func validBinding(entry map[string]any) error {
	b, err := BindingRow(entry)
	if err != nil {
		return err
	}
	if len(b.Keys) == 0 && b.Class == "" {
		return fmt.Errorf("needs a key or a class")
	}
	return core.BindingActionError(b)
}

// bindingsLayout is bindings.json: a list of rows (or {"bindings": [...]}),
// the user's ahead of the defaults, so a row on a built-in row's key, mode,
// scope and guard is the one that runs. An entry is written as one row
// naming its record id; when it moves off the built-in's key, a second row
// unbinds the built-in's.
func bindingsLayout() Layout {
	return Layout{
		Empty: func() any { return []any{} },
		Entries: func(doc any) (map[string]map[string]any, error) {
			rows, err := rowList(doc)
			if err != nil {
				return nil, err
			}
			out := map[string]map[string]any{}
			for id, i := range bindingRowIndex(rows) {
				b, err := decodeRow(rows[i])
				if err != nil {
					return nil, fmt.Errorf("row %d: %w", i+1, err)
				}
				out[id] = pickFields(BindingFields(b), bindingRecordFields)
			}
			return out, nil
		},
		Put: func(doc any, id string, entry, base map[string]any) (any, error) {
			rows, err := rowList(doc)
			if err != nil {
				return nil, err
			}
			at, found := bindingRowIndex(rows)[id]
			if !found {
				at = len(rows)
			}
			var kept []any
			for i, r := range rows {
				m, _ := r.(map[string]any)
				if (found && i == at) || data.Text(m[BindingRowUnbinds]) == id {
					if i < at {
						at--
					}
					continue
				}
				kept = append(kept, r)
			}
			if entry == nil {
				return withRows(doc, kept), nil
			}
			row, err := BindingRow(entry)
			if err != nil {
				return nil, err
			}
			add := []any{rowMap(row, BindingRowID, id)}
			if base != nil {
				if old, err := BindingRow(base); err == nil && bindingSlot(old) != bindingSlot(row) {
					clear := core.Binding{Scope: old.Scope, Mode: old.Mode, Keys: old.Keys, Class: old.Class, When: old.When,
						Phase: old.Phase, As: old.As, Unbind: true}
					add = append(add, rowMap(clear, BindingRowUnbinds, id))
				}
			}
			at = min(at, len(kept))
			return withRows(doc, slices.Insert(kept, at, add...)), nil
		},
	}
}

// bindingRowIndex is the index of each row by the record id it is served
// as: the id it names, else its hash as a row of the user's file (the
// second identical row "-2", as the binding source numbers them).
func bindingRowIndex(rows []any) map[string]int {
	out := map[string]int{}
	seen := map[string]int{}
	for i, r := range rows {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		id := data.Text(m[BindingRowID])
		if id == "" {
			b, err := decodeRow(m)
			if err != nil {
				continue
			}
			base := BindingID(data.ProvenanceUserConfig, b)
			id = base
			if n := seen[base]; n > 0 {
				id = fmt.Sprintf("%s-%d", base, n+1)
			}
			seen[base]++
		}
		out[id] = i
	}
	return out
}

// bindingSlot is what a row is matched on: two rows with the same slot are
// one key, and the first one wins.
func bindingSlot(b core.Binding) string {
	return fmt.Sprint(b.Scope, "\x00", b.Mode, "\x00", b.Keys, "\x00", b.Class, "\x00", b.When, "\x00", b.Phase, "\x00", b.As)
}

func decodeRow(r any) (core.Binding, error) {
	var b core.Binding
	return b, remarshal(r, &b)
}

// rowMap is row as a file row, with key set to value.
func rowMap(row core.Binding, key, value string) map[string]any {
	out := map[string]any{}
	_ = remarshal(row, &out)
	out[key] = value
	return out
}

func pickFields(m map[string]any, fields []string) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		if v, ok := m[f]; ok && v != nil {
			out[f] = v
		}
	}
	return out
}

func refOf(kind, id string) any {
	if id == "" {
		return nil
	}
	return map[string]any{"kind": kind, "id": id}
}
