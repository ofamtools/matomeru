package configsources

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
)

// definitionLayer is the writer named name over dir, serving served's
// records as the app's sources would.
func definitionLayer(t *testing.T, dir, name string, served map[string]map[string]any) Definitions {
	t.Helper()
	at := func() time.Time { return time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC) }
	lookup := func(_, id string) (map[string]any, bool) { f, ok := served[id]; return maps.Clone(f), ok }
	for _, d := range DefinitionLayers(dir, lookup, at) {
		if d.Name == name {
			return d
		}
	}
	t.Fatalf("no definition layer %q", name)
	return Definitions{}
}

// edit writes set as the store's field writes do, and returns what the
// override file's entry held before, for undo.
func edit(t *testing.T, d data.RecordWriter, kind, id string, set map[string]any) map[string]any {
	t.Helper()
	_, before, _, err := d.Current(kind, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Write(kind, id, set, nil); err != nil {
		t.Fatalf("write %s %v: %v", id, set, err)
	}
	return before
}

// restore writes the entry back as it was, as the store's undo of an entry
// does (applySourceEntry); restoring an empty entry deletes the override.
func restore(t *testing.T, d data.RecordWriter, kind, id string, entry map[string]any) {
	t.Helper()
	_, owned, _, err := d.Current(kind, id)
	if err != nil {
		t.Fatal(err)
	}
	var unset []string
	for k := range owned {
		if _, keep := entry[k]; !keep {
			unset = append(unset, k)
		}
	}
	if err := d.Write(kind, id, entry, unset); err != nil {
		t.Fatalf("restore %s: %v", id, err)
	}
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func backups(t *testing.T, path string) []string {
	t.Helper()
	out, _ := filepath.Glob(path + ".bak-*")
	return out
}

// A setting record's value is written to settings.json (the built-in
// default never), the effective setting follows, undo puts the file back
// and deleting the override restores the built-in.
func TestDefinitionsSettingWritesSettingsJSON(t *testing.T) {
	dir := t.TempDir()
	defaults := map[string]any{"ui.toast": true, "ui.theme": "dark"}
	served := map[string]map[string]any{"ui.toast": {"key": "ui.toast", "value": true, "default": true, FieldSource: data.ProvenanceBuiltin}}
	d := definitionLayer(t, dir, SettingsSourceName, served)
	effective := func() bool {
		s, err := config.LoadSettings([]byte(fileText(t, d.Path)), defaults)
		if err != nil {
			t.Fatal(err)
		}
		return s.Bool("ui.toast", true)
	}
	if err := os.WriteFile(d.Path, []byte(`{"ui.theme": "light"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	was := fileText(t, d.Path)

	before := edit(t, d, "setting", "ui.toast", map[string]any{"value": "false"}) // typed text takes the default's type
	if effective() {
		t.Fatalf("ui.toast still on after the edit: %s", fileText(t, d.Path))
	}
	if served, owned, _, _ := d.Current("setting", "ui.toast"); served["value"] != false || owned["value"] != false {
		t.Fatalf("served %v owned %v, want value false", served, owned)
	}
	if len(backups(t, d.Path)) != 1 {
		t.Fatalf("backups %v, want the dated one taken before the first write", backups(t, d.Path))
	}

	restore(t, d, "setting", "ui.toast", before)
	if !effective() || !jsonEqualText(t, fileText(t, d.Path), was) {
		t.Fatalf("after undo settings.json = %s, want %s", fileText(t, d.Path), was)
	}

	edit(t, d, "setting", "ui.toast", map[string]any{"value": false})
	restore(t, d, "setting", "ui.toast", nil)
	if !effective() || !jsonEqualText(t, fileText(t, d.Path), was) {
		t.Fatalf("after deleting the override settings.json = %s", fileText(t, d.Path))
	}
	edit(t, d, "setting", "ui.toast", map[string]any{"value": true}) // the default's value writes nothing
	if !jsonEqualText(t, fileText(t, d.Path), was) {
		t.Fatalf("writing the default changed settings.json: %s", fileText(t, d.Path))
	}
}

// A route record's edit writes a whole routes.json row replacing the
// bundled one; the route set every reader loads follows, unsetting the
// field restores the bundled route (the row goes), and so does deleting it.
func TestDefinitionsRouteWritesRoutesJSON(t *testing.T) {
	dir := t.TempDir()
	builtin, err := routes.Embedded()
	if err != nil || len(builtin) == 0 {
		t.Fatalf("embedded routes: %v", err)
	}
	r := builtin[0]
	served := map[string]map[string]any{r.Key(): r.Fields()}
	d := definitionLayer(t, dir, RoutesSourceName, served)
	label := func() string {
		set, err := routes.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range set.All() {
			if x.Key() == r.Key() {
				return x.Label
			}
		}
		t.Fatalf("route %s gone", r.Key())
		return ""
	}

	before := edit(t, d, "route", r.Key(), map[string]any{"label": "Renamed"})
	if label() != "Renamed" {
		t.Fatalf("label %q after the edit; routes.json = %s", label(), fileText(t, d.Path))
	}
	restore(t, d, "route", r.Key(), before)
	if label() != r.Label || fileText(t, d.Path) != "[]\n" {
		t.Fatalf("after undo label %q routes.json %q", label(), fileText(t, d.Path))
	}

	edit(t, d, "route", r.Key(), map[string]any{"label": "Renamed"})
	if err := d.Write("route", r.Key(), nil, []string{"label"}); err != nil {
		t.Fatal(err)
	}
	if label() != r.Label || fileText(t, d.Path) != "[]\n" {
		t.Fatalf("unsetting the label kept routes.json %q", fileText(t, d.Path))
	}
	edit(t, d, "route", r.Key(), map[string]any{"label": "Renamed"})
	restore(t, d, "route", r.Key(), nil)
	if label() != r.Label {
		t.Fatalf("deleting the override left label %q", label())
	}
}

// A built-in binding's edit is one bindings.json row naming the binding's
// id, ahead of the defaults, so the keymap runs it; moving it to another key
// unbinds the built-in key too. Undo and deleting the override restore the
// built-in row.
func TestDefinitionsBindingWritesBindingsJSON(t *testing.T) {
	dir := t.TempDir()
	base := core.Binding{Mode: "normal", Keys: []string{"g", "x"}, Command: "app.quit", Hint: "quit"}
	id := BindingID(data.ProvenanceBuiltin, base)
	fields := BindingFields(base)
	fields[FieldSource] = data.ProvenanceBuiltin
	d := definitionLayer(t, dir, BindingsSourceName, map[string]map[string]any{id: fields})
	merged := func() []core.Binding {
		user, err := config.LoadBindings([]byte(fileText(t, d.Path)))
		if err != nil {
			t.Fatal(err)
		}
		return config.MergeBindings([]core.Binding{base}, user)
	}
	// first is the row that runs on keys in normal mode: the first one there.
	first := func(keys ...string) core.Binding {
		rows := merged()
		i := slices.IndexFunc(rows, func(b core.Binding) bool { return b.Mode == "normal" && slices.Equal(b.Keys, keys) })
		if i < 0 {
			return core.Binding{}
		}
		return rows[i]
	}

	before := edit(t, d, "binding", id, map[string]any{"hint": "leave"})
	if row := first("g", "x"); row.Hint != "leave" || row.Command != "app.quit" {
		t.Fatalf("g x runs %+v after the edit; bindings.json = %s", row, fileText(t, d.Path))
	}
	if served, _, ok, _ := d.Current("binding", id); !ok || served["hint"] != "leave" || served["key"] != "g x" {
		t.Fatalf("served %v", served)
	}
	moved := edit(t, d, "binding", id, map[string]any{"key": "g y"})
	if first("g", "y").Command != "app.quit" || !first("g", "x").Unbind {
		t.Fatalf("after moving the key: g y %+v, g x %+v", first("g", "y"), first("g", "x"))
	}

	restore(t, d, "binding", id, moved)
	if first("g", "x").Hint != "leave" || first("g", "y").Command != "" {
		t.Fatalf("undoing the move: bindings.json = %s", fileText(t, d.Path))
	}
	restore(t, d, "binding", id, before)
	if row := first("g", "x"); row.Hint != "quit" || fileText(t, d.Path) != "[]\n" {
		t.Fatalf("undoing the edit: bindings.json = %s", fileText(t, d.Path))
	}

	edit(t, d, "binding", id, map[string]any{"key": "g z", "hint": "leave"})
	restore(t, d, "binding", id, nil)
	if first("g", "x").Hint != "quit" || first("g", "z").Command != "" || fileText(t, d.Path) != "[]\n" {
		t.Fatalf("deleting the override: bindings.json = %s", fileText(t, d.Path))
	}
}

func jsonEqualText(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal([]byte(a), &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(b), &y); err != nil {
		t.Fatal(err)
	}
	return equalJSON(x, y)
}

// A field record's edit is its noun's fields list in schemas.json (a
// built-in noun's override) and the registry follows at once; unsetting
// the key (undo) restores the built-in field and the override goes, and so
// does deleting the field's entry.
func TestDefinitionsFieldWritesSchemasJSON(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dir := t.TempDir()
	f := Fields{Nouns: NewNouns(dir, store.Registry())}
	task, _ := store.Registry().Get("task")
	field := task.Fields[0]
	id := "task." + field.Name
	description := func() string {
		sc, _ := store.Registry().Get("task")
		for _, fs := range sc.Fields {
			if fs.Name == field.Name {
				return fs.Description
			}
		}
		t.Fatalf("task lost field %s", field.Name)
		return ""
	}
	schemas := func() string { return fileText(t, filepath.Join(dir, "schemas.json")) }

	before := edit(t, f, "field", id, map[string]any{"description": "changed"})
	if description() != "changed" || len(before) != 0 {
		t.Fatalf("description %q (owned before %v); schemas.json = %s", description(), before, schemas())
	}
	if err := f.Write("field", id, nil, []string{"description"}); err != nil {
		t.Fatal(err)
	}
	if description() != field.Description || strings.Contains(schemas(), `"fields"`) {
		t.Fatalf("after undo description %q; schemas.json = %s", description(), schemas())
	}
	edit(t, f, "field", id, map[string]any{"description": "changed", "required": true})
	restore(t, f, "field", id, nil)
	if description() != field.Description || strings.Contains(schemas(), `"fields"`) {
		t.Fatalf("after deleting the override description %q; schemas.json = %s", description(), schemas())
	}
}
