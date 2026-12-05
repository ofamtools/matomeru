package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/app"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/core"
)

// isolateHome points every config and state directory at temp dirs, so a
// test never reads the owner's.
// It returns the config directory, with settings (JSON) as settings.json.
func isolateHome(t *testing.T, settings string) string {
	t.Helper()
	home := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "MTM_CONFIG_DIR"} {
		t.Setenv(k, filepath.Join(home, strings.ToLower(k)))
	}
	cfg := filepath.Join(home, "mtm_config_dir")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// searchFixture fills the store at db with records of three nouns sharing
// the word "zephyr" and returns a short name for each ref's text.
func searchFixture(t *testing.T, db string) map[string]string {
	t.Helper()
	s, err := data.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	who := core.Actor{Kind: "user", ID: "test"}
	names := map[string]string{}
	add := func(name, kind string, fields map[string]any) core.Ref {
		rec, _, err := s.Create(data.CreateInput{Kind: kind, Fields: fields}, who)
		if err != nil {
			t.Fatal(err)
		}
		names[name] = data.RefText(rec.Ref())
		return rec.Ref()
	}
	task := add("task", data.KindTask, map[string]any{"title": "Zephyr login fix", "priority": "P1"})
	add("task2", data.KindTask, map[string]any{"title": "Zephyr docs", "priority": "P3"})
	old := add("old", data.KindTask, map[string]any{"title": "Zephyr old migration", "priority": "P1"})
	note := add("note", data.KindNote, map[string]any{"title": "Zephyr auth notes"})
	add("doc", data.KindDocument, map[string]any{"title": "Zephyr design"})
	if _, _, err := s.Relate(data.RelateInput{From: note, Kind: data.RelAbout, To: task}, who); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []core.Ref{task, note} {
		if _, err := s.Tag(ref, "zurgent", who); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Archive(old, who); err != nil {
		t.Fatal(err)
	}
	return names
}

// The picker (&), mtm search and MCP data.query find the same records, in
// the same order, for the same query text: one engine behind all three.
func TestSearchSameHitsOnEverySurface(t *testing.T) {
	// The action log is off: each search is an action whose arguments hold
	// the query text, which the next search would find.
	cfg := isolateHome(t, `{"ui.actionLogEnabled": false}`)
	db := filepath.Join(t.TempDir(), "search.db")
	names := searchFixture(t, db)
	c := cli{t: t, db: db}

	store, err := data.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	a, err := app.New(store, app.Options{ConfigDir: cfg})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	d := app.NewDriver(a, 140, 40)
	box := mcpui.NewToolbox(store, nil)
	actor := core.Actor{Kind: "agent", ID: "test"}

	picker := func(q string) []string {
		d.Send(core.CommandEvent{Command: core.Command{ID: "search.global", Args: map[string]any{"query": q}}})
		if a.Modal() != "search.global" {
			t.Fatalf("%q: search.global opened modal %q", q, a.Modal())
		}
		var out []string
		for _, it := range a.PickerItems() {
			out = append(out, it.ID)
		}
		for i := 0; i < 4 && a.Modal() != ""; i++ {
			d.Keys("esc") // stop typing, clear the query, close
		}
		if a.Modal() != "" {
			t.Fatalf("%q: esc left modal %q open", q, a.Modal())
		}
		return out
	}
	cliHits := func(q string) []string {
		var res data.SearchResult
		if err := json.Unmarshal([]byte(c.json("search", q)), &res); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, h := range res.Hits {
			out = append(out, data.RefText(h.Ref))
		}
		return out
	}
	mcpHits := func(q string) []string {
		raw, _ := json.Marshal(map[string]any{"q": q})
		v, err := box.Call(context.Background(), actor, mcpui.ToolQuery, raw)
		if err != nil {
			t.Fatalf("%q: data.query: %v", q, err)
		}
		res, ok := v.(*mcpui.QueryResult)
		if !ok {
			t.Fatalf("%q: data.query answered %T", q, v)
		}
		var out []string
		for _, h := range res.Hits {
			out = append(out, data.RefText(h.Ref))
		}
		return out
	}

	cases := []struct {
		q    string
		want []string
	}{
		{"zephyr", []string{"task", "task2", "note", "doc"}},
		{"kind:task zephyr", []string{"task", "task2"}},
		{"#zurgent", []string{"task", "note"}},
		{"zephyr priority:P1", []string{"task"}},
		{"kind:note about.priority:P1", []string{"note"}},
		{"kind:task about>0", []string{"task"}},
		{"kind:task ( priority:P3 | #zurgent )", []string{"task", "task2"}},
		{"zephyr !kind:task", []string{"note", "doc"}},
		{"zephyr\nkind:note,document", []string{"note", "doc"}}, // a newline is a space
		{"archiveStatus:archived", []string{"old"}},
	}
	for _, tc := range cases {
		want := make([]string, 0, len(tc.want))
		for _, n := range tc.want {
			want = append(want, names[n])
		}
		p, cl, m := picker(tc.q), cliHits(tc.q), mcpHits(tc.q)
		if !slices.Equal(p, cl) || !slices.Equal(p, m) {
			t.Errorf("%q: picker %v, mtm search %v, data.query %v", tc.q, p, cl, m)
		}
		got := slices.Clone(p)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%q: found %v, want %v", tc.q, got, want)
		}
	}

	// mtm <noun> list --q is the same engine restricted to the noun, and
	// --field is a clause of it (a bare id matches a reference).
	if out := c.ok("task", "list", "--q", "#zurgent"); !strings.Contains(out, "Zephyr login fix") || strings.Contains(out, "Zephyr auth notes") {
		t.Errorf("task list --q #zurgent:\n%s", out)
	}
	if out := c.ok("task", "list", "--field", "priority=P3"); !strings.Contains(out, "Zephyr docs") || strings.Contains(out, "Zephyr login fix") {
		t.Errorf("task list --field priority=P3:\n%s", out)
	}
	// Text by default: the noun, id, label and the properties that matched.
	if out := c.ok("search", "zephyr priority:P1"); !strings.Contains(out, "KIND") || !strings.Contains(out, "priority, title") {
		t.Errorf("mtm search text:\n%s", out)
	}
}

// A search saved from the picker (s) is a query record: listed, starred
// and run from the CLI by ref, opened again in the picker (o), and a
// collection whose members are its results (over, the Show page's Results).
func TestSavedQueryFromPicker(t *testing.T) {
	cfg := isolateHome(t, `{"ui.actionLogEnabled": false}`)
	db := filepath.Join(t.TempDir(), "saved.db")
	names := searchFixture(t, db)
	c := cli{t: t, db: db}
	store, err := data.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	a, err := app.New(store, app.Options{ConfigDir: cfg})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	d := app.NewDriver(a, 140, 40)

	// A preset search as the kinds menu opens one (query, title, openRoute).
	d.Send(core.CommandEvent{Command: core.Command{ID: "search.global", Args: map[string]any{"query": "#zurgent", "title": "Urgent", "openRoute": "show"}}})
	d.Keys("esc", "a", "s") // normal mode, archived too, save
	saved, err := store.Query(data.Query{Kind: "search.query"})
	if err != nil || len(saved.Items) != 1 {
		t.Fatalf("after s: %d saved queries (%v); status %q", len(saved.Items), err, a.Status())
	}
	q := saved.Items[0]
	if q.Text("queryText") != "#zurgent" || !q.Bool("includeArchived") || q.Text("title") != "#zurgent" || q.Text("openRoute") != "show" {
		t.Fatalf("saved query fields %v", q.Fields)
	}
	ref := data.RefText(q.Ref())
	for i := 0; i < 4 && a.Modal() != ""; i++ {
		d.Keys("esc")
	}

	if out := c.ok("query", "list"); !strings.Contains(out, "#zurgent") {
		t.Fatalf("query list:\n%s", out)
	}
	c.ok("query", "star", q.ID)
	var res data.SearchResult
	if err := json.Unmarshal([]byte(c.json("search", "--query", ref)), &res); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range res.Hits {
		got = append(got, data.RefText(h.Ref))
	}
	slices.Sort(got)
	want := []string{names["task"], names["note"]}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("mtm search --query %s: %v, want %v", ref, got, want)
	}
	if out := c.ok("search", "--query", ref, "kind:note"); strings.Contains(out, "Zephyr login fix") || !strings.Contains(out, "Zephyr auth notes") {
		t.Fatalf("mtm search --query with words narrows:\n%s", out)
	}

	// Its members are its results: what over runs on, and the Show page's
	// Results section.
	members, err := store.Members(q.Ref(), 1)
	if err != nil || len(members) != 2 {
		t.Fatalf("members %v (%v)", members, err)
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: "route.open", Args: map[string]any{"ref": ref}}})
	if frame := d.Frame(); !strings.Contains(frame, "Results") || !strings.Contains(frame, "Zephyr auth notes") {
		t.Fatalf("Show page lacks the Results section:\n%s", frame)
	}

	// o on its page (search.query.open) runs it again in the picker from its text
	// and options.
	d.Keys("o")
	if a.Modal() != "search.global" {
		t.Fatalf("o on the query's page opened %q (mode %q, focus %q, status %q)", a.Modal(), a.Mode(), a.Focus(), a.Status())
	}
	if items := a.PickerItems(); len(items) != 2 {
		t.Fatalf("search.query.open lists %d rows", len(items))
	}
}
