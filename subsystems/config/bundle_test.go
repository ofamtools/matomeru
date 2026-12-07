package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems/catalog"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/ui"
	"ofam.dev/matomeru/subsystems/values"
)

const bookmarkBundle = `{
  "kind": "bookmark",
  "title": "Bookmark",
  "plural": "Bookmarks",
  "icon": "◆",
  "parent": "task",
  "refs": ["note"],
  "fields": [{"name": "url", "type": "string"}],
  "defaultColumns": ["title", "url"],
  "verbs": [
    {"method": "visit", "description": "Visit the bookmark", "composedOf": [{"verb": "route.push", "args": {"view": "bookmark"}}]},
    {"id": "bookmark.inspect", "description": "Inspect the bookmark", "composedOf": [{"verb": "route.push", "args": {"view": "bookmark"}}]}
  ],
  "bindings": [
    {"keys": ["v"], "verb": "bookmark.visit", "hint": "visit"},
    {"keys": ["i"], "verb": "bookmark.inspect"}
  ],
  "pages": [
    {"id": "bookmark", "title": "Bookmark page", "regions": [{"id": "summary", "title": "Summary", "kind": "detail"}]}
  ],
  "routes": [
    {"path": "bookmark/show", "name": "show", "pageTemplate": "bookmark", "isDefault": true},
    {"path": "bookmark/task", "subjectKind": "task", "pageTemplate": "bookmark"}
  ],
  "theme": {"name": "paper", "description": "Bookmark colors", "tones": {"focus": {"fg": "accent"}}}
}`

func TestNounBundleRegistersConfigRecords(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "nouns/bookmark.json", bookmarkBundle)
	cfg := loadConfig(t, dir)

	noun := configRecord(t, cfg, "noun", "bookmark")
	wantFields := values.Map{
		"kind": "bookmark", "title": "Bookmark", "plural": "Bookmarks", "icon": "◆",
		"parent": "task", "refs": []any{"note"},
		"fields":         []any{values.Map{"name": "url", "type": "string"}},
		"defaultColumns": []any{"title", "url"},
	}
	for name, want := range wantFields {
		if got := noun[name]; !reflect.DeepEqual(got, want) {
			t.Errorf("bookmark.%s = %#v, want %#v", name, got, want)
		}
	}

	visit := configRecord(t, cfg, "verb", "bookmark.visit")
	if visit["method"] != "visit" || len(visit["composedOf"].([]any)) != 1 {
		t.Errorf("visit verb = %#v", visit)
	}
	if inspect := configRecord(t, cfg, "verb", "bookmark.inspect"); inspect["description"] != "Inspect the bookmark" {
		t.Errorf("inspect verb = %#v", inspect)
	}

	defaultBinding := configRecord(t, cfg, "binding", bookmarkBindingID("v"))
	if defaultBinding["nounKind"] != "bookmark" || defaultBinding["verb"] != "bookmark.visit" {
		t.Errorf("visit binding = %#v", defaultBinding)
	}

	route := configRecord(t, cfg, "route", "bookmark/show")
	if route["subjectKind"] != "bookmark" || route["pageTemplate"] != "bookmark" {
		t.Fatalf("show route = %#v", route)
	}
	explicitRoute := configRecord(t, cfg, "route", "bookmark/task")
	if explicitRoute["subjectKind"] != "task" {
		t.Errorf("task route = %#v", explicitRoute)
	}

	view := values.Args(route).String("pageTemplate", "")
	page, err := ui.NewConfigured(cfg.Over(nil), cfg.Settings(), cfg.Pages()).Open(values.Route{View: view})
	if err != nil || page.Title() != "Bookmark page" || len(page.Regions()) != 1 {
		t.Errorf("open bundle route page = %q with %d regions, %v", page.Title(), len(page.Regions()), err)
	}
	if theme := configRecord(t, cfg, "theme", "paper"); theme["description"] != "Bookmark colors" || theme["tones"] == nil {
		t.Errorf("theme = %#v", theme)
	}
}

func TestNounBundleSeparateFilesTakePrecedence(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "nouns/bookmark.json", bookmarkBundle)
	writeConfig(t, dir, "nouns/task.json", `{"kind":"task","title":"Bundled task title"}`)
	cfg := loadConfig(t, dir)

	task := configRecord(t, cfg, "noun", "task")
	if task["title"] != "Bundled task title" || task["plural"] != "Tasks" {
		t.Fatalf("bundle layered over built-in task = %#v", task)
	}

	writeConfig(t, dir, "nouns.json", `[{"kind":"task","title":"User task title"}]`)
	writeConfig(t, dir, "verbs.json", `[{"id":"bookmark.visit","description":"User visit"}]`)
	writeConfig(t, dir, "bindings.json", `[
	  {"nounKind":"bookmark","keys":["v"],"verb":"bookmark.inspect"},
	  {"nounKind":"bookmark","keys":["i"],"unbind":true}
	]`)
	writeConfig(t, dir, "pages/bookmark.json", `{"title":"User bookmark page"}`)
	writeConfig(t, dir, "routes.json", `[{"path":"bookmark/show","label":"User route"}]`)
	writeConfig(t, dir, "themes.json", `[{"name":"paper","description":"User colors"}]`)
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}

	if got := configRecord(t, cfg, "noun", "task"); got["title"] != "User task title" || got["plural"] != "Tasks" {
		t.Errorf("separate noun override = %#v", got)
	}
	if got := configRecord(t, cfg, "verb", "bookmark.visit"); got["description"] != "User visit" || got["composedOf"] == nil {
		t.Errorf("separate verb override = %#v", got)
	}
	if got := configRecord(t, cfg, "binding", bookmarkBindingID("v")); got["verb"] != "bookmark.inspect" || got["hint"] != "visit" {
		t.Errorf("separate binding override = %#v", got)
	}
	if got := configRecord(t, cfg, "binding", bookmarkBindingID("i")); got["unbind"] != true {
		t.Errorf("separate unbind = %#v", got)
	}

	bindings, err := cfg.Query(values.QuerySpec{Kind: "binding", Where: values.Map{"nounKind": "bookmark"}})
	if err != nil || len(bindings.Items()) != 2 {
		t.Errorf("effective bookmark bindings = %v, %v", bindings.Items(), err)
	}

	page, ok, err := cfg.Pages().PageConfig("bookmark")
	if err != nil || !ok || page.Title != "User bookmark page" || len(page.Regions) != 1 {
		t.Errorf("separate page override = %+v, %v", page, err)
	}
	if got := configRecord(t, cfg, "route", "bookmark/show"); got["label"] != "User route" || got["subjectKind"] != "bookmark" {
		t.Errorf("separate route override = %#v", got)
	}
	if got := configRecord(t, cfg, "theme", "paper"); got["description"] != "User colors" || got["tones"] == nil {
		t.Errorf("separate theme override = %#v", got)
	}
}

func TestNounBundleBindingPrecedenceUsesTheCatalogSlot(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "nouns/bookmark.json", `{
	  "kind":"bookmark",
	  "bindings":[{"id":"bookmark-help","nounKind":"app","keys":["?"],"verb":"app.quit"}]
	}`)
	cfg := loadConfig(t, dir)
	if got := helpBinding(t, cfg); got.Verb != "app.quit" {
		t.Errorf("bundle binding over built-in slot = %+v", got)
	}

	writeConfig(t, dir, "bindings.json", `[{"nounKind":"app","keys":["?"],"unbind":true}]`)
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := helpBinding(t, cfg); !got.Unbind {
		t.Errorf("separate binding over bundle slot = %+v", got)
	}
}

func TestNounBundleReloadPublishesAllFileLayersTogether(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "nouns/bookmark.json", bookmarkBundle)
	cfg := loadConfig(t, dir)

	writeConfig(t, dir, "nouns/bookmark.json", `{"kind":"bookmark","title":"Changed"}`)
	writeConfig(t, dir, "bindings.json", `[broken]`)
	if err := cfg.Reload(); err == nil || !strings.Contains(err.Error(), "bindings.json") {
		t.Fatalf("reload invalid user bindings = %v", err)
	}
	if got := configRecord(t, cfg, "noun", "bookmark")["title"]; got != "Bookmark" {
		t.Errorf("failed reload changed title to %v", got)
	}

	if err := os.Remove(filepath.Join(dir, "bindings.json")); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := configRecord(t, cfg, "noun", "bookmark")["title"]; got != "Changed" {
		t.Errorf("reloaded title = %v", got)
	}
	if _, err := cfg.Load(values.Ref{Kind: "binding", ID: bookmarkBindingID("v")}); err == nil {
		t.Error("load of removed bundle binding succeeded")
	}
}

func writeConfig(t *testing.T, dir, relative, contents string) {
	t.Helper()
	path := filepath.Join(dir, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func loadConfig(t *testing.T, dir string) *config.Config {
	t.Helper()
	cfg, err := config.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func configRecord(t *testing.T, cfg *config.Config, kind, id string) values.Map {
	t.Helper()
	record, err := cfg.Load(values.Ref{Kind: kind, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return record.Raw()
}

func bookmarkBindingID(key string) string {
	return catalog.RuleID(values.BindingRule{NounKind: "bookmark", Keys: []string{key}})
}

func helpBinding(t *testing.T, cfg *config.Config) values.BindingRule {
	t.Helper()
	cat := catalog.New()
	bindings, err := cfg.Query(values.QuerySpec{Kind: "binding", Where: values.Map{"nounKind": "app"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range bindings.Items() {
		row, err := json.Marshal(record.Raw())
		if err != nil {
			t.Fatal(err)
		}
		var rule values.BindingRule
		if err := json.Unmarshal(row, &rule); err != nil {
			t.Fatal(err)
		}
		if _, err := cat.ForNoun(rule.NounKind).Bind(rule); err != nil {
			t.Fatal(err)
		}
	}
	for _, rule := range cat.ForNoun("app").Bindings("normal") {
		if len(rule.Keys) == 1 && rule.Keys[0] == "?" {
			return rule
		}
	}
	t.Fatal("no app binding for ?")
	return values.BindingRule{}
}
