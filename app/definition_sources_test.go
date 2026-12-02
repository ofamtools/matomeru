package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
)

// definitionApp is an app over a memory store and a temp config directory
// whose settings.json and bindings.json set one key and add one row.
func definitionApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(settingsFileName, `{"ui.density": "compact"}`)
	write(bindingsFileName, `[{"mode": "normal", "keys": ["g", "z", "q"], "command": "nouns.pick", "hint": "nouns"}]`)
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(store, Options{ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return a, dir
}

// listDefinitions reads kind through its registry source as the app does:
// Revision on the UI goroutine, then Records.
func listDefinitions(t *testing.T, a *App, kind string) []data.Record {
	t.Helper()
	name, src := a.recordSourceFor(kind)
	if !strings.HasPrefix(name, definitionSourcePrefix) {
		t.Fatalf("%s is served by %q, want a %s source", kind, name, definitionSourcePrefix)
	}
	src.Revision(kind)
	recs, err := src.Records(context.Background(), kind)
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// Every meta-noun lists its registry: records with unique ids, their
// provenance set, and references that name registered nouns and resolve
// among the served records of their kind.
func TestDefinitionSources(t *testing.T) {
	a, dir := definitionApp(t)
	cases := []struct {
		kind, id, source, definedIn string
	}{
		{"noun", "task", data.ProvenanceBuiltin, "data/nouns/task.json"},
		{"field", "task.title", data.ProvenanceBuiltin, "data/nouns/task.json"},
		{"verb", "nouns.pick", data.ProvenanceBuiltin, "defaults/verbs/routes.json"},
		{"verb", "harness.edit", data.ProvenanceBuiltin, "defaults/catalogs/harness.json"},
		{"binding", "", data.ProvenanceUserConfig, filepath.Join(dir, bindingsFileName)},
		{"mode", "normal", data.ProvenanceBuiltin, modesFile},
		{"route", "*.show", data.ProvenanceBuiltin, "defaults/routes/universal.json"},
		{"setting", "ui.density", data.ProvenanceUserConfig, filepath.Join(dir, settingsFileName)},
		{"setting", "ui.theme", data.ProvenanceBuiltin, defaultSettingsDir},
	}
	served := map[string]map[string]data.Record{}
	for _, c := range cases {
		if served[c.kind] != nil {
			continue
		}
		byID := map[string]data.Record{}
		for _, rec := range listDefinitions(t, a, c.kind) {
			if _, dup := byID[rec.ID]; dup || rec.ID == "" {
				t.Errorf("%s: id %q is empty or repeated", c.kind, rec.ID)
			}
			if rec.Text("source") == "" || rec.Text("definedIn") == "" {
				t.Errorf("%s %s: provenance not set: source=%q definedIn=%q", c.kind, rec.ID, rec.Text("source"), rec.Text("definedIn"))
			}
			byID[rec.ID] = rec
		}
		if len(byID) == 0 {
			t.Fatalf("%s lists no records", c.kind)
		}
		served[c.kind] = byID
	}
	for _, c := range cases {
		rec, ok := served[c.kind][c.id]
		if c.id == "" {
			rec, ok = userBinding(served[c.kind])
		}
		if !ok || rec.Text("source") != c.source || rec.Text("definedIn") != c.definedIn {
			t.Errorf("%s %q: found=%v source=%q definedIn=%q, want %q %q", c.kind, c.id, ok, rec.Text("source"), rec.Text("definedIn"), c.source, c.definedIn)
		}
	}
	for _, byID := range served {
		for _, rec := range byID {
			checkRefs(t, a, served, rec)
		}
	}
}

func userBinding(byID map[string]data.Record) (data.Record, bool) {
	for _, rec := range byID {
		if rec.Text("source") == data.ProvenanceUserConfig && rec.Text("key") == "g z q" {
			return rec, true
		}
	}
	return data.Record{}, false
}

func checkRefs(t *testing.T, a *App, served map[string]map[string]data.Record, rec data.Record) {
	t.Helper()
	for name, v := range rec.Fields {
		m, isMap := v.(map[string]any)
		ref, ok := data.AsRef(v)
		if !isMap || !ok || len(m) != 2 {
			continue
		}
		if _, registered := a.Store.Registry().Get(ref.Kind); !registered {
			t.Errorf("%s %s.%s names %q, which is not a noun", rec.Kind, rec.ID, name, ref.Kind)
			continue
		}
		if records := served[ref.Kind]; records != nil {
			if _, found := records[ref.ID]; !found {
				t.Errorf("%s %s.%s -> %s:%s is not among the served %s records", rec.Kind, rec.ID, name, ref.Kind, ref.ID, ref.Kind)
			}
		}
	}
}

// A binding added while the app runs is listed at once: the keymap's stamp
// moves, the source lists again, and the new row is the user's.
func TestDefinitionSourceRevision(t *testing.T) {
	a, dir := definitionApp(t)
	_, src := a.recordSourceFor("binding")
	rev := src.Revision("binding")
	if again := src.Revision("binding"); again != rev {
		t.Fatalf("revision moved with nothing changed: %d -> %d", rev, again)
	}
	before := listDefinitions(t, a, "binding")
	var verb string
	for _, info := range ActionsOf(a.bind.bindings, a.bind.specs) {
		if !info.Bound && !info.Internal {
			verb = info.ID
			break
		}
	}
	a.bindAction(verb)
	if src.Revision("binding") == rev {
		t.Fatal("binding a verb did not move the bindings revision")
	}
	after := listDefinitions(t, a, "binding")
	if len(after) != len(before)+1 {
		t.Fatalf("got %d bindings after binding %s, want %d", len(after), verb, len(before)+1)
	}
	found := false
	for _, rec := range after {
		ref, _ := data.AsRef(rec.Fields["verb"])
		found = found || ref.ID == verb && rec.Text("definedIn") == filepath.Join(dir, bindingsFileName)
	}
	if !found {
		t.Fatalf("the new row for %s is not listed as the user's", verb)
	}
}
