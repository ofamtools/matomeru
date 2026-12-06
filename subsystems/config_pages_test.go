package subsystems_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/ui"
	"ofam.dev/matomeru/subsystems/values"
)

// openConfiguredPrototype opens a prototype over a fresh store and the
// config of dir, seeded with the prototype graph.
func openConfiguredPrototype(t *testing.T, dir string) (*subsystems.Prototype, []values.Record) {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatalf("data.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New(dir)
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	tasks, _, _ := seedPrototypeGraph(t, proto)
	return proto, tasks
}

// TestNounOverridesReachHierarchyAtStart proves a noun's hierarchy edited
// on disk is the live records hierarchy of the next prototype over it.
func TestNounOverridesReachHierarchyAtStart(t *testing.T) {
	dir := t.TempDir()
	rows := `[{"kind": "note", "parent": "lane", "refs": ["task"]}]`
	if err := os.WriteFile(filepath.Join(dir, "nouns.json"), []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	proto, _ := openConfiguredPrototype(t, dir)
	if got := proto.Records().Hierarchy()["note"]; got.Parent != "lane" || !slices.Equal(got.Refs, []string{"task"}) {
		t.Errorf("records hierarchy note = %+v", got)
	}
	if note := mustLoad(t, proto.Config(), values.Ref{Kind: "noun", ID: "note"}); note.Field("plural").IsZero() {
		t.Error("a partial user row hides the built-in noun's other properties")
	}
}

func mustLoad(t *testing.T, c *config.Config, ref values.Ref) values.Record {
	t.Helper()
	rec, err := c.Load(ref)
	if err != nil {
		t.Fatalf("load %s: %v", ref, err)
	}
	return rec
}

func mustSet(t *testing.T, rec values.Record, field string, value any) values.Record {
	t.Helper()
	res, err := rec.Set(field, value)
	if err != nil {
		t.Fatalf("set %s.%s: %v", rec.Ref(), field, err)
	}
	return res.Record()
}

// readRows reads a JSON array config file.
func readRows(t *testing.T, path string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(b, &rows); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return rows
}

func rowWith(rows []map[string]any, field, value string) (map[string]any, bool) {
	for _, row := range rows {
		if row[field] == value {
			return row, true
		}
	}
	return nil, false
}

// TestBuiltinPagesLoadFromJSON proves every built-in page is a JSON file
// the config store holds as a page record, and opens through it.
func TestBuiltinPagesLoadFromJSON(t *testing.T) {
	names, err := fs.Glob(ui.PageFiles(), "*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"index", "explorer", "portal", "rich", "show", "edit", "configs"} {
		if !slices.Contains(names, want+".json") {
			t.Errorf("no built-in page file %s.json", want)
		}
	}
	proto, tasks := openConfiguredPrototype(t, "")
	ref := tasks[0].Ref()
	routes := map[string]values.Route{
		"index":    {View: "index", Params: values.Map{"kind": "task"}},
		"explorer": {View: "explorer", Params: values.Map{"kinds": []string{"task", "lane", "setting"}}},
		"portal":   {View: "portal"},
		"rich":     {View: "rich", Params: values.Map{"kind": "task", "groupBy": "workStatus"}},
		"show":     {View: "show", Ref: &ref},
		"edit":     {View: "edit", Ref: &ref},
		"configs":  {View: "configs"},
	}
	for id, route := range routes {
		rec := mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: id})
		regions, _ := rec.Raw()["regions"].([]any)
		page, err := proto.UI().Open(route)
		if err != nil {
			t.Fatalf("open %s: %v", id, err)
		}
		if len(page.Regions()) != len(regions) || len(regions) == 0 {
			t.Errorf("%s: %d regions, page record has %d", id, len(page.Regions()), len(regions))
		}
		if len(page.Warnings()) > 0 {
			t.Errorf("%s: warnings %v", id, page.Warnings())
		}
		if _, err := proto.Rendering().Paint(proto.UI().Project(proto.UI().Mount(page)), values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 100, Height: 30}}); err != nil {
			t.Errorf("%s: paint: %v", id, err)
		}
	}
	configs, _ := proto.UI().Open(routes["configs"])
	groups := configs.Regions()[0].Nav().Groups()
	if len(groups) != 7 || groups[0].Items.Empty() {
		t.Fatalf("configs groups = %d (first empty: %v)", len(groups), len(groups) > 0 && groups[0].Items.Empty())
	}
}

const customBoard = `{
  "id": "custom_board",
  "title": "Board",
  "regions": [
    {"id": "columns", "titleFrom": "plural", "kind": "nav", "viewKey": "grouped",
     "source": {"from": "query", "kind": "task", "groupByParam": "groupBy"}},
    {"id": "card", "title": "Card", "kind": "detail", "viewKey": "show", "follows": "columns"}
  ]
}`

// TestUserPageDropInNeedsNoGo proves a page file dropped into the config
// directory opens like a built-in one, with no Go code of its own.
func TestUserPageDropInNeedsNoGo(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pages", "custom_board.json"), []byte(customBoard), 0o644); err != nil {
		t.Fatal(err)
	}
	proto, _ := openConfiguredPrototype(t, dir)
	page, err := proto.UI().Open(values.Route{View: "custom_board", Params: values.Map{"groupBy": "workStatus"}})
	if err != nil {
		t.Fatalf("open custom_board: %v", err)
	}
	regions := page.Regions()
	if page.Title() != "Board" || len(regions) != 2 || regions[1].Follows() != regions[0].ID() {
		t.Fatalf("custom_board = %q %d regions", page.Title(), len(regions))
	}
	if got := len(regions[0].Nav().Groups()); got != 2 {
		t.Errorf("groups by workStatus = %d, want 2", got)
	}

	// A page dropped in while running opens after a reload.
	later := strings.ReplaceAll(customBoard, "custom_board", "later_board")
	if err := os.WriteFile(filepath.Join(dir, "pages", "later_board.json"), []byte(later), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := proto.UI().Open(values.Route{View: "later_board"}); err == nil {
		t.Fatal("later_board opened before the reload")
	}
	if err := proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	if _, err := proto.UI().Open(values.Route{View: "later_board"}); err != nil {
		t.Fatalf("open later_board after reload: %v", err)
	}
}

// TestConfigEditsPersistAndReload proves an edit through Record.Set writes
// the kind's JSON file atomically, reaches the running app at once, and is
// there in a fresh ConfigStore of the same directory.
func TestConfigEditsPersistAndReload(t *testing.T) {
	dir := t.TempDir()
	proto, _ := openConfiguredPrototype(t, dir)
	var changes []string
	proto.Config().OnReload(func(c config.Change) { changes = append(changes, c.Kind()) })

	// noun: the built-in hierarchy is part of each noun record, and an edit
	// to a noun's parent, refs and paths reaches the live records hierarchy.
	if got := mustLoad(t, proto.Config(), values.Ref{Kind: "noun", ID: "lane"}).Field("parent").DisplayText(); got != "task" {
		t.Errorf("noun:lane parent = %q, want task (records/hierarchy.json)", got)
	}
	note := mustLoad(t, proto.Config(), values.Ref{Kind: "noun", ID: "note"})
	note = mustSet(t, note, "parent", "task")
	mustSet(t, note, "paths", map[string]any{"owner": []string{"task", "project"}})
	if row, ok := rowWith(readRows(t, filepath.Join(dir, "nouns.json")), "kind", "note"); !ok || row["parent"] != "task" || row["paths"] == nil {
		t.Errorf("nouns.json note = %v", row)
	}
	live := proto.Records().Hierarchy()["note"]
	if live.Parent != "task" || !slices.Equal(live.Paths["owner"], []string{"task", "project"}) {
		t.Errorf("records hierarchy note = %+v", live)
	}
	children := mustLoad(t, proto.Config(), values.Ref{Kind: "noun", ID: "task"}).Related("noun")
	if children.Where("kind", "note").Empty() {
		t.Error("noun:task does not relate to its child noun:note")
	}

	// page: the index page's focus, live in the next Open.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: "index"}), "focus", "noun.detail")
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil || !strings.HasSuffix(page.FocusID(), "/noun.detail") {
		t.Errorf("index focus = %q (%v)", page.FocusID(), err)
	}

	// binding: move "?" to F1; the running catalog follows.
	help := findBinding(t, proto.Config(), "app.help")
	mustSet(t, help, "keys", []string{"f1"})
	bound := boundKeys(proto.Catalog().ForNoun("app").Bindings("normal"))
	if !slices.Contains(bound, "f1->app.help") || slices.Contains(bound, "?->app.help") {
		t.Errorf("app bindings = %v", bound)
	}
	if row, ok := rowWith(readRows(t, filepath.Join(dir, "bindings.json")), "verb", "app.help"); !ok || !slices.Equal(anyStrings(row["keys"]), []string{"f1"}) {
		t.Errorf("bindings.json app.help = %v", row)
	}

	// setting: index.view, live in the next Open.
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "index.view"}), "value", "cards")
	page, _ = proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if got := page.Regions()[0].ViewKey(); got != "cards" {
		t.Errorf("index list view = %q, want cards", got)
	}

	if !slices.Equal(changes, []string{"noun", "noun", "page", "binding", "setting"}) {
		t.Errorf("reload hooks saw %v", changes)
	}
	if tmp, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(tmp) > 0 {
		t.Errorf("left temp files %v", tmp)
	}

	fresh, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[values.Ref][2]string{
		{Kind: "noun", ID: "note"}:          {"parent", "task"},
		{Kind: "page", ID: "index"}:         {"focus", "noun.detail"},
		{Kind: "setting", ID: "index.view"}: {"value", "cards"},
		help.Ref():                          {"keys", "f1"},
	}
	for ref, want := range checks {
		if got := mustLoad(t, fresh, ref).Field(want[0]).DisplayText(); got != want[1] && !strings.Contains(got, want[1]) {
			t.Errorf("fresh %s.%s = %q, want %q", ref, want[0], got, want[1])
		}
	}
}

func findBinding(t *testing.T, c *config.Config, verb string) values.Record {
	t.Helper()
	set, err := c.Query(values.QuerySpec{Kind: "binding", Where: values.Map{"verb": verb}})
	rec, ok := set.First()
	if err != nil || !ok {
		t.Fatalf("no binding of %s: %v", verb, err)
	}
	return rec
}

func boundKeys(rules []values.BindingRule) []string {
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		out = append(out, strings.Join(r.Keys, " ")+"->"+r.Verb)
	}
	return out
}

func anyStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// TestConfigStoreConcurrentEdits edits and reads the store from many
// goroutines (run under -race).
func TestConfigStoreConcurrentEdits(t *testing.T) {
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			rec, err := cfg.Load(values.Ref{Kind: "setting", ID: "screen.width"})
			if err == nil {
				_, err = rec.Set("value", 100+i)
			}
			if err != nil {
				t.Error(err)
			}
			_, _ = cfg.Query(values.QuerySpec{Kind: "setting", Page: &values.Pagination{}})
		})
	}
	wg.Wait()
	if got := cfg.Settings().Int("screen.width", 0); got < 100 || got > 107 {
		t.Errorf("screen.width = %d", got)
	}
}
