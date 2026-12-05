package app

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/contextitems"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/core"
)

// kindsApp is an app over a store file in a temp dir holding one project,
// with a config dir holding files (name to contents).
func kindsApp(t *testing.T, files map[string]string) (*App, *Driver, string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dbPath := filepath.Join(dir, "store.db")
	store, err := data.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if _, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Kinds project"}}, User); err != nil {
		t.Fatal(err)
	}
	a, err := New(store, Options{FS: smokeFS(), ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return a, NewDriver(a, 120, 36), dbPath
}

func addContext(t *testing.T, a *App, kind, value string, project *core.Ref) core.Ref {
	t.Helper()
	fields := map[string]any{"title": kind + " " + value, "value": value, "contextKind": kind}
	if project != nil {
		fields["task"] = map[string]any{"kind": project.Kind, "id": project.ID}
	}
	rec, _, err := a.Store.Create(data.CreateInput{Kind: data.KindContext, Fields: fields}, User)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Ref()
}

// menuEntry is the kinds menu's entry for path.
func menuEntry(t *testing.T, a *App, path string) routeMenuEntry {
	t.Helper()
	for _, e := range a.routeMenuEntries(routeMenuGroupAccess, a.menuChain(a.State())) {
		if e.route.Path == path {
			return e
		}
	}
	t.Fatalf("no kinds menu entry %s", path)
	return routeMenuEntry{}
}

// A kind a user's context_rules.json adds gets its kinds menu row (with its
// count) and opens the list of exactly its items, with no other change; the
// menu's counts are the value tallies, not a count of the records.
func TestKindsMenuUserKind(t *testing.T) {
	rules := `{"rules": [{"id": "ticket.key", "kind": "ticket", "matcher": "regex", "pattern": "\\b(TCK-[0-9]+)\\b", "group": 1}]}`
	a, d, dbPath := kindsApp(t, map[string]string{mcpui.ContextRulesFile: rules})
	ticket := addContext(t, a, "ticket", "TCK-7", nil)
	addContext(t, a, "pr", "o/r#1", nil)

	d.Keys("\"")
	if a.Modal() != routeMenuModalID {
		t.Fatalf("\" opened modal %q (status %q)", a.Modal(), a.Status())
	}
	for _, e := range a.routeMenuEntries(routeMenuGroupAccess, a.menuChain(a.State())) {
		if slices.Contains([]string{"j", "k", "q", "i"}, e.key) { // the list's motions and the picker's own keys stay
			t.Errorf("%s took the menu key %q", e.route.Title(), e.key)
		}
	}
	e := menuEntry(t, a, "menu.access.context.ticket")
	if !e.counted || e.count != 1 || e.key == "" {
		t.Fatalf("ticket entry = key %q count %d (counted %v), want a key and 1", e.key, e.count, e.counted)
	}

	// Counts come from the tallies: a hand-set tally shows as is.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE value_tallies SET count = 41 WHERE kind = 'context' AND prop = 'contextKind' AND value = 'ticket'"); err != nil {
		t.Fatal(err)
	}
	if got := menuEntry(t, a, "menu.access.context.ticket").count; got != 41 {
		t.Fatalf("ticket count after the tally changed = %d, want the tally (41)", got)
	}
	setSettingForTest(t, a, SetRoutesMenuCounts, false)
	if e := menuEntry(t, a, "menu.access.context.ticket"); e.counted {
		t.Fatal("routes.menuCounts off still counts")
	}

	d.Keys(e.key)
	if a.Modal() != globalSearchModalID {
		t.Fatalf("key %s opened modal %q (status %q)", e.key, a.Modal(), a.Status())
	}
	got := globalSearchHits(t, a)
	if !slices.Equal(got, []string{data.RefText(ticket)}) {
		t.Fatalf("ticket list = %v, want only %s", got, data.RefText(ticket))
	}
}

// Each kind's generated entry lists exactly that kind: the current project's
// items first, every project's after p.
func TestKindsMenuEveryKindScoped(t *testing.T) {
	a, d, _ := kindsApp(t, nil)
	roots, err := a.Store.Query(data.Query{Kind: data.KindTask, Roots: true})
	if err != nil || len(roots.Items) == 0 {
		t.Fatalf("no project: %v", err)
	}
	proj := roots.Items[0].Ref()
	schema, _ := a.Store.Registry().Get(data.KindContext)
	field, _ := schema.Field("contextKind")
	in, out := map[string]string{}, map[string]string{}
	for _, kind := range field.Enum {
		in[kind] = data.RefText(addContext(t, a, kind, "in-"+kind, &proj))
		out[kind] = data.RefText(addContext(t, a, kind, "out-"+kind, nil))
	}
	for _, kind := range field.Enum {
		e := menuEntry(t, a, "menu.access.context."+kind)
		if e.count != 2 {
			t.Errorf("%s count = %d, want 2", kind, e.count)
		}
		args := map[string]any{"project": data.RefText(proj)}
		for k, v := range e.route.PageParams {
			args[k] = v
		}
		d.Send(core.CommandEvent{Command: core.Command{ID: CmdSearchGlobal, Args: args, Actor: User}})
		if got := globalSearchHits(t, a); !slices.Equal(got, []string{in[kind]}) {
			t.Errorf("%s in the project: %v, want %s", kind, got, in[kind])
		}
		d.Keys("esc", "p")
		want := []string{in[kind], out[kind]}
		slices.Sort(want)
		if got := globalSearchHits(t, a); !slices.Equal(got, want) {
			t.Errorf("%s every project: %v, want %v", kind, got, want)
		}
		d.Keys("esc", "esc", "esc")
	}
}

// Open on a context item does what its kind's row says, for every kind
// row: a verb with its args, the value in the reader, or a handler on its
// target. A ref item opened from its list (route open) opens the record.
func TestContextKindRowsOpen(t *testing.T) {
	a, d, _ := kindsApp(t, nil)
	rs := a.contextRules()
	task := firstTask(t, a)
	values := map[string]string{"ref": data.RefText(task.Ref()), "dir": t.TempDir(), "branch": "feat/x"}
	for kind := range rs.File().Kinds {
		v := values[kind]
		if v == "" {
			v = "https://example.com/" + kind
		}
		ref := addContext(t, a, kind, v, nil)
		rec, err := a.Store.Get(ref)
		if err != nil {
			t.Fatal(err)
		}
		target, ok := a.targetOf(*rec)
		if !ok {
			t.Fatalf("%s: nothing to open", kind)
		}
		spec := rs.KindSpec(kind)
		switch {
		case spec.Open != nil:
			if target.verb != spec.Open.Command {
				t.Errorf("%s opens with %q, want its row's %q", kind, target.verb, spec.Open.Command)
			}
		case spec.Show == contextitems.ShowTarget:
			if target.verb != "" || target.body != "" || target.path == "" {
				t.Errorf("%s: verb %q body %q path %q, want its target", kind, target.verb, target.body, target.path)
			}
		default:
			if target.body == "" || target.verb != "" {
				t.Errorf("%s: body %q verb %q, want its value in the reader", kind, target.body, target.verb)
			}
		}
	}

	// A ref item picked in its list (the only one: its row above) opens
	// the record it names.
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdSearchGlobal, Args: map[string]any{
		"query": "kind:context contextKind=ref", "scope": "all", "openRoute": "open"}, Actor: User}})
	if got := len(globalSearchHits(t, a)); got != 1 {
		t.Fatalf("ref items listed: %d, want 1", got)
	}
	d.Keys("enter")
	if a.Modal() != "" {
		t.Fatalf("enter left modal %q (status %q)", a.Modal(), a.Status())
	}
	if ref, ok := a.subject(a.State(), core.Command{}); !ok || ref != task.Ref() {
		t.Fatalf("enter on the ref item focused %v (status %q), want %s", ref, a.Status(), data.RefText(task.Ref()))
	}
}

func firstTask(t *testing.T, a *App) data.Record {
	t.Helper()
	res, err := a.Store.Query(data.Query{Kind: data.KindTask, Limit: 1})
	if err != nil || len(res.Items) == 0 {
		t.Fatalf("no task: %v", err)
	}
	return res.Items[0]
}
