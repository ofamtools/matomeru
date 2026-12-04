package app

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	bundled "ofam.dev/matomeru/defaults/pages"
	"ofam.dev/matomeru/ext"
	"ofam.dev/matomeru/routes"
	"ofam.dev/ochazuke/core"
)

// An extension's catalog contributes pages and routes in the schema of
// defaults/pages/*.json and defaults/routes/*.json, through the same loaders
// and renderer: a built-in page moved verbatim into a catalog renders
// identically, and a page of the extension's own is a listed page that its
// route opens and the page picker lists.
func TestExtensionCatalogPagesAndRoutesLoadLikeBuiltIns(t *testing.T) {
	a, d := liveApp(t, false, Options{})
	for _, title := range []string{"amber job", "indigo job"} {
		if _, _, err := a.Store.Create(data.CreateInput{Kind: data.KindRun, Fields: map[string]any{"title": title}}, User); err != nil {
			t.Fatal(err)
		}
	}
	open := func(id string) {
		t.Helper()
		d.Send(core.CommandEvent{Command: core.Command{ID: core.CmdPageOpen, Args: map[string]any{"id": id}, Actor: User}})
		if a.Space() != id {
			t.Fatalf("page.open %s landed on %q", id, a.Space())
		}
	}
	rendered := func(id string) string {
		t.Helper()
		node, ok := a.renderDataPage(id, a.State())
		if !ok {
			t.Fatalf("page %s does not render", id)
		}
		b, err := json.Marshal(node)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	mount := func(catalog string) {
		t.Helper()
		m, err := ext.ParseManifest([]byte(catalog))
		if err != nil {
			t.Fatal(err)
		}
		if err := a.MountCatalog("/bin/true", m); err != nil {
			t.Fatal(err)
		}
	}

	builtin, err := fs.ReadFile(bundled.Files, "runs.json")
	if err != nil {
		t.Fatal(err)
	}
	open(SpaceRuns)
	want, wantFrame := rendered(SpaceRuns), d.Frame()
	mount(`{"name":"test-extension","pages":[` + string(builtin) + `]}`)
	open(SpaceRuns)
	if got := rendered(SpaceRuns); got != want {
		t.Fatalf("the built-in Runs page from a catalog renders differently:\n got %s\nwant %s", got, want)
	}
	if frame := d.Frame(); frame != wantFrame {
		t.Fatalf("the built-in Runs page from a catalog draws differently:\n%s\nwant\n%s", frame, wantFrame)
	}
	mount(`{"name":"test-extension","pages":[` + strings.Replace(string(builtin), `"title": "Runs"`, `"title": "Runs from the extension"`, 1) + `]}`)
	open(SpaceRuns)
	if !strings.Contains(d.Frame(), "Runs from the extension") {
		t.Fatalf("the catalog's definition is not the one drawn:\n%s", d.Frame())
	}

	mount(`{"name":"test-extension",
		"pages":[{"id":"ext-board","slug":"ext-board","title":"Extension board","pageKind":"app",
			"root":{"kind":"table","id":"ext-board.table","focusable":true,"traits":["filter"],
				"props":{"noun":"run","columns":[{"key":"title","title":"Board run"}]}}}],
		"routes":[{"subjectKind":"app","name":"ext-board","label":"Extension board","pageTemplate":"ext-board"}]}`)
	if !a.isValidTopTab("ext-board") {
		t.Fatalf("the extension's page is not in the page list: %v", pageListIDs(a))
	}
	r, ok := a.routeSet().Find(routes.AppKind, "ext-board")
	if !ok || r.Source != data.ProvenanceExtensionPrefix+"test-extension" {
		t.Fatalf("the extension's route did not load with its source: %+v %v", r, ok)
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdRouteOpen, Args: map[string]any{"route": "app.ext-board"}, Actor: User}})
	if frame := d.Frame(); a.Space() != "ext-board" || !strings.Contains(frame, "Board run") || !strings.Contains(frame, "indigo job") {
		t.Fatalf("route.open app.ext-board: space %q\n%s", a.Space(), frame)
	}
	listed := false
	for _, item := range a.pagesPickAppItems() {
		listed = listed || strings.Contains(item.ID, "ext-board")
	}
	if !listed {
		t.Fatal("the page picker does not list the extension's page")
	}
}
