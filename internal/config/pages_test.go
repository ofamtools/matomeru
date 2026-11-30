package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/ochazuke/ui"
)

func TestLoadPages(t *testing.T) {
	base, err := LoadPages("")
	if err != nil {
		t.Fatal(err)
	}
	pages, err := base.Resolve(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	idx := slices.IndexFunc(pages, func(p PageDefinition) bool { return p.Slug == "runs" })
	if idx < 0 {
		t.Fatal("embedded Runs page is missing")
	}
	pilot := pages[idx]
	if pilot.PageKind != AppPageKind || pilot.ID != "runs" {
		t.Fatalf("embedded Runs identity: %+v", pilot)
	}
	node := pilot.Root.ByID("runs.table")
	if node == nil || !node.Focusable || !slices.Contains(node.Traits, "filter") {
		t.Fatalf("embedded Runs table: %+v", node)
	}
	props, bound, err := BoundPageTable(*node)
	if err != nil || !bound || props.Noun != "run" || len(props.Columns) != 4 {
		t.Fatalf("bound table: %+v, %v, %v", props, bound, err)
	}

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "pages", "runs.json")
	if err := os.WriteFile(path, []byte(`{"slug":"runs","title":"User Runs","pageKind":"app","root":{"kind":"text"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pages", "invalid.json"),
		[]byte(`{"title":"Broken","root":{"kind":"text"},"route":"typo"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := LoadPages(dir)
	if err == nil || !strings.Contains(err.Error(), "invalid.json") {
		t.Fatalf("unknown create-page field should identify its file: %v", err)
	}
	extension := pilot
	extension.Title = "Extension Runs"
	stored := PageDefinition{ID: pilot.ID, Slug: "history", Title: "Stored Runs", PageKind: AppPageKind, Root: ui.ViewNode{Kind: ui.KindText}}
	for _, tc := range []struct {
		name       string
		files      PageFiles
		extensions []PageDefinition
		stored     []PageDefinition
		title      string
		route      string
	}{
		{"extension", base, []PageDefinition{extension}, nil, "Extension Runs", "runs"},
		{"file overrides extension by route", files, []PageDefinition{extension}, nil, "User Runs", "runs"},
		{"store overrides file by ID", files, []PageDefinition{extension}, []PageDefinition{stored}, "Stored Runs", "history"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.files.Resolve(tc.extensions, tc.stored)
			if err != nil || len(got) != len(pages) || got[idx].Title != tc.title || got[idx].Slug != tc.route {
				t.Fatalf("resolved %v, %v", got, err)
			}
		})
	}
}

func TestLoadPagesValidatesBoundNodes(t *testing.T) {
	for _, tc := range []struct {
		name string
		root string
		want string
	}{
		{"duplicate IDs", `{"kind":"vstack","id":"same","children":[{"kind":"text","id":"same"}]}`, "used twice"},
		{"invalid bound columns", `{"kind":"table","id":"table","props":{"noun":"run","columns":5}}`, "columns"},
		{"invalid panel target", `{"kind":"panel","props":{"selectionOf":"missing"}}`, "not a bound table"},
		{"legacy static columns", `{"kind":"table","props":{"columns":["Name"],"rows":[["Example"]],"legacyProp":true}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var page PageDefinition
			if err := json.Unmarshal([]byte(`{"title":"Probe","pageKind":"app","root":`+tc.root+`}`), &page); err != nil {
				t.Fatal(err)
			}
			err := page.Validate()
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("validation = %v, wanted %q", err, tc.want)
			}
		})
	}
}

func TestLoadPagesWarnsWithoutDroppingProps(t *testing.T) {
	var page PageDefinition
	if err := json.Unmarshal([]byte(`{"pageKind":"app","title":"Probe","root":{"kind":"table","id":"table","props":{
		"noun":"run","columns":["title",{"name":"exitCode","label":"Exit"}],"extra":true}}}`), &page); err != nil {
		t.Fatal(err)
	}
	if err := page.Validate(); err != nil {
		t.Fatal(err)
	}
	props, _, err := BoundPageTable(page.Root)
	if err != nil || !slices.Equal(props.Columns, []PageTableColumn{{Key: "title", Title: "title"}, {Key: "exitCode", Title: "Exit"}}) {
		t.Fatalf("authored columns: %+v, %v", props.Columns, err)
	}
	if got := page.PropWarnings(); len(got) != 1 || !strings.Contains(got[0], "extra") || page.Root.Props["extra"] != true {
		t.Fatalf("warnings: %v, props: %v", got, page.Root.Props)
	}
}
