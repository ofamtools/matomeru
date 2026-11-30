package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/traits"
)

func TestPagesDataRunsInteraction(t *testing.T) {
	a, d := liveApp(t, false, Options{})
	for _, title := range []string{"amber job", "indigo job"} {
		if _, _, err := a.Store.Create(data.CreateInput{Kind: data.KindRun, Fields: map[string]any{"title": title}}, User); err != nil {
			t.Fatal(err)
		}
	}
	d.Keys("3")
	if a.Space() != SpaceRuns || a.Focus() != runsTable {
		t.Fatalf("route or focus changed: %s %s\n%s", a.Space(), a.Focus(), d.Frame())
	}
	node := findNode(a, runsTable)
	if node == nil || !slices.Contains(node.Traits, traits.TraitFilter) {
		t.Fatalf("Runs table is missing its declared trait: %+v", node)
	}

	selected := func() string {
		t.Helper()
		row, ok := a.nav.tables[runsTable].FocusedRow()
		if !ok {
			t.Fatalf("no selected row\n%s", d.Frame())
		}
		return data.Text(row.Cells["title"])
	}
	if got := selected(); got != "amber job" {
		t.Fatalf("first row = %q", got)
	}
	d.Keys("j")
	if got := selected(); got != "indigo job" {
		t.Fatalf("selected after j = %q", got)
	}
	if detail := findNode(a, "runs.detail"); detail == nil || detail.Title != "indigo job" {
		t.Fatalf("details did not follow selection: %+v", detail)
	}
	d.Keys("4", "3")
	if a.Focus() != runsTable || selected() != "indigo job" {
		t.Fatalf("focus or selection changed on re-entry: %s / %s", a.Focus(), selected())
	}
	d.Keys("/")
	if a.Mode() != ModeFilter {
		t.Fatalf("slash did not enter filter mode: %s", a.Mode())
	}
	d.Type("indigo")
	d.Keys("enter")
	if filtered := d.Frame(); a.Mode() != ModeNormal || a.Focus() != runsTable ||
		!strings.Contains(filtered, "indigo job") || strings.Contains(filtered, "amber job") {
		t.Fatalf("filter failed: mode=%s focus=%s\n%s", a.Mode(), a.Focus(), filtered)
	}
	d.Keys("/", "ctrl+x", "enter")
	if !strings.Contains(d.Frame(), "amber job") {
		t.Fatalf("clear did not restore the list:\n%s", d.Frame())
	}
}

func TestPagesDataOverrideThroughFilesAndMCP(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	userPage := `{
		"slug":"runs","title":"Local run history","pageKind":"app",
		"root":{"kind":"table","id":"runs.table","focusable":true,"traits":["filter"],
			"props":{"noun":"run","columns":[{"key":"title","title":"Local command"}]}}
	}`
	if err := os.WriteFile(filepath.Join(dir, "pages", "runs.json"), []byte(userPage), 0o600); err != nil {
		t.Fatal(err)
	}
	a, d := liveApp(t, false, Options{ConfigDir: dir})
	extension, err := ext.ParseManifest([]byte(`{"name":"test-extension","pages":[` +
		strings.ReplaceAll(userPage, "Local", "Extension") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.MountCatalog("/bin/true", extension); err != nil {
		t.Fatal(err)
	}
	d.Keys("3")
	if frame := d.Frame(); a.Space() != SpaceRuns || a.Focus() != runsTable ||
		!strings.Contains(frame, "Local run history") || !strings.Contains(frame, "Local command") ||
		strings.Contains(frame, "Extension command") || findNode(a, "runs.split") != nil {
		t.Fatalf("local definition did not replace the whole embedded and extension definitions:\n%s", frame)
	}

	raw := json.RawMessage(strings.ReplaceAll(userPage, "Local", "Stored"))
	if _, err := a.Router.Call(t.Context(), User, mcpui.ToolCreatePage, raw); err != nil {
		t.Fatal(err)
	}
	wake(d)
	if frame := d.Frame(); a.Focus() != runsTable || !strings.Contains(frame, "Stored run history") ||
		!strings.Contains(frame, "Stored command") || strings.Contains(frame, "Local command") {
		t.Fatalf("MCP definition did not take precedence:\n%s", frame)
	}
}
