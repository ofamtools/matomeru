package subsystems_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/decks"
	"ofam.dev/matomeru/subsystems/values"
)

func writePickerPage(t *testing.T, dir, id, body string) {
	t.Helper()
	pages := filepath.Join(dir, "pages")
	if err := os.MkdirAll(pages, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pages, id+".json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mountPickerOrigin(t *testing.T, proto *subsystems.Prototype) values.Screen {
	t.Helper()
	page, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	return proto.UI().Mount(page)
}

func assertRouteLayer(t *testing.T, screen values.Screen, key string, z int) {
	t.Helper()
	if screen.Top().Z() != z || screen.ActiveRoute().Key() != key {
		t.Fatalf("got %s at Z=%d, want %s at Z=%d", screen.ActiveRoute().Key(), screen.Top().Z(), key, z)
	}
}

func TestPagePickerShortcutsListRegisteredPages(t *testing.T) {
	dir := t.TempDir()
	writePickerPage(t, dir, "custom_board", customBoard)
	writePickerPage(t, dir, "custom_detail", `{
		"id": "custom_detail",
		"regions": [{"kind": "detail", "viewKey": "show", "source": {"from": "record"}}]
	}`)
	for i := range values.DefaultPageSize {
		id := fmt.Sprintf("extra_%03d", i)
		writePickerPage(t, dir, id, fmt.Sprintf(`{"id":%q,"regions":[{"kind":"markdown","viewKey":"markdown"}]}`, id))
	}
	proto, _ := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)
	lastPage := fmt.Sprintf("extra_%03d", values.DefaultPageSize-1)

	for _, keys := range [][]string{{"g", "p"}, {"ctrl+p"}} {
		picker := listKeys(t, proto, origin, keys...)
		assertRouteLayer(t, picker, "page_picker", 1)
		if got := picker.Top().Page().ID(); got != "page_picker" {
			t.Fatalf("%v opened page ID %q", keys, got)
		}
		rows := collectionRegion(t, picker).Nav().VisibleItems().Items()
		hasPage := func(id string) bool {
			return slices.ContainsFunc(rows, func(row values.Record) bool {
				return row.Ref() == (values.Ref{Kind: "page", ID: id})
			})
		}
		for _, id := range []string{"portal", "rich", "explorer", "configs", "inbox", "files", "ai_tools",
			"skill_runner", "checklists", "review_deck", "index", "custom_board", lastPage} {
			if !hasPage(id) {
				t.Errorf("%v did not list page:%s", keys, id)
			}
		}
		for _, id := range []string{"custom_detail", "edit", "help", "confirm_quit", "page_picker"} {
			if hasPage(id) {
				t.Errorf("%v offered contextual page:%s as a tab", keys, id)
			}
		}
	}
	mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: "custom_detail"})
}

func TestPagePickerSearchFilterSelectionAndCancel(t *testing.T) {
	dir := t.TempDir()
	writePickerPage(t, dir, "custom_board", customBoard)
	proto, _ := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 40}}
	picker := listKeys(t, proto, origin, "g", "p")
	assertQueryBar(t, proto, picker, target, "", "")
	all := collectionRegion(t, picker).Nav().VisibleItems().Len()

	picker = listKeys(t, proto, picker, "j")
	if got := collectionRegion(t, picker).Nav().Window().Cursor; got != 1 {
		t.Fatalf("j moved to row %d", got)
	}
	picker = listKeys(t, proto, picker, "k")
	if got := collectionRegion(t, picker).Nav().Window().Cursor; got != 0 {
		t.Fatalf("k moved to row %d", got)
	}
	picker = listKeys(t, proto, picker, "G")
	if got := collectionRegion(t, picker).Nav().Window().Cursor; got != all-1 {
		t.Fatalf("G moved to row %d, want %d", got, all-1)
	}
	picker = listKeys(t, proto, picker, "g", "g")
	if got := collectionRegion(t, picker).Nav().Window().Cursor; got != 0 {
		t.Fatalf("gg moved to row %d", got)
	}

	picker = listKeys(t, proto, picker, "g", "/")
	picker = prototypeKey(t, proto, picker, "paste", "Board")
	assertQueryBar(t, proto, picker, target, "Search · substring /", "Board")
	search := collectionRegion(t, picker).Nav()
	if search.VisibleItems().Len() != all || len(search.MatchIndices()) != 1 {
		t.Fatalf("search kept %d rows with matches %v", search.VisibleItems().Len(), search.MatchIndices())
	}
	picker = listKeys(t, proto, picker, "esc")
	assertRouteLayer(t, picker, "page_picker", 1)

	picker = listKeys(t, proto, picker, "/")
	picker = prototypeKey(t, proto, picker, "paste", "Board")
	assertQueryBar(t, proto, picker, target, "Filter · substring /", "Board")
	assertTitles(t, collectionRegion(t, picker).Nav(), "Board")
	opened := listKeys(t, proto, picker, "enter")
	assertRouteLayer(t, opened, "custom_board", 0)
	tabs := opened.Tabs()
	if pages := tabs.Pages(); len(pages) != 2 || pages[tabs.Active()].Route().View != "custom_board" {
		t.Fatalf("active tab = %d, tabs = %v", tabs.Active(), pages)
	}
	back := listKeys(t, proto, opened, "ctrl+o")
	assertRouteLayer(t, back, "portal", 0)
	forward := listKeys(t, proto, back, "ctrl+i")
	assertRouteLayer(t, forward, "custom_board", 0)
	cancelled := listKeys(t, proto, forward, "ctrl+p", "esc")
	assertRouteLayer(t, cancelled, "custom_board", 0)
	if cancelled.Top().Page().FocusID() != forward.Top().Page().FocusID() || cancelled.Tabs().Active() != forward.Tabs().Active() {
		t.Fatal("cancel changed the prior page's focus or active tab")
	}
}

func TestPagePickerOpensTasksSkillRunnerAndReviewDeck(t *testing.T) {
	proto, _ := openConfiguredPrototype(t, "")
	origin := mountPickerOrigin(t, proto)
	deck, err := proto.Decks().Create(decks.DeckSpec{
		Title: "Architecture review", Entries: []decks.EntrySpec{{Title: "Check bindings"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	selectPage := func(query string) values.Screen {
		t.Helper()
		picker := listKeys(t, proto, origin, "ctrl+p", "/")
		picker = prototypeKey(t, proto, picker, "paste", query)
		return listKeys(t, proto, picker, "enter")
	}

	tasks := selectPage("page:index")
	assertRouteLayer(t, tasks, "index:task", 0)
	for _, route := range []values.Route{
		{View: "index", Params: values.Map{"kind": "lane"}},
		{View: "index", SetSpec: &values.QuerySpec{Kind: "lane"}},
	} {
		page, err := proto.UI().Open(route)
		if err != nil || page.Route().Key() != "index:lane" || page.Title() != "Lanes" {
			t.Fatalf("explicit kind on %v opened %q (%q): %v", route, page.Route().Key(), page.Title(), err)
		}
	}

	for _, runner := range []values.Screen{selectPage("page:skill_runner"), listKeys(t, proto, origin, "9")} {
		route := runner.ActiveRoute()
		if runner.Top().Z() != 0 || route.View != "skill_runner" || route.Ref == nil ||
			route.Ref.Kind != "ai_run" || runner.Top().Page().Record().Ref() != *route.Ref {
			t.Fatalf("expected a prepared run in Skill Runner, got %s", runner.FormatSummary())
		}
		loaded, err := proto.UI().Open(values.Route{View: "skill_runner", Ref: route.Ref})
		if err != nil || loaded.Record().Ref() != *route.Ref {
			t.Fatalf("existing Skill Runner subject = %s, error = %v", loaded.Record().Ref(), err)
		}
	}

	decksPage := selectPage("page:review_deck")
	assertRouteLayer(t, decksPage, "review_deck", 0)
	assertTitles(t, collectionRegion(t, decksPage).Nav(), "Architecture review")
	deckPage := listKeys(t, proto, decksPage, "enter")
	assertRouteLayer(t, deckPage, "review_deck:"+deck.Ref().String(), 0)
	assertTitles(t, collectionRegion(t, deckPage).Nav(), "Check bindings")
}

func TestPagePickerKeepsOverlayWhenOpenerFails(t *testing.T) {
	dir := t.TempDir()
	writePickerPage(t, dir, "recursive", `{"id":"recursive","openWith":"test.reopenPage"}`)
	writePickerPage(t, dir, "missing", `{"id":"missing","openWith":"test.missingVerb"}`)
	if err := os.WriteFile(filepath.Join(dir, "verbs.json"), []byte(`[{
		"id":"test.reopenPage", "composedOf":[{"verb":"route.open","args":{"page":"page:recursive"}}]
	}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	proto, _ := openConfiguredPrototype(t, dir)
	origin := mountPickerOrigin(t, proto)
	for id, errText := range map[string]string{"recursive": "recursive invocation", "missing": "test.missingVerb"} {
		t.Run(id, func(t *testing.T) {
			picker := listKeys(t, proto, origin, "ctrl+p", "/")
			picker = prototypeKey(t, proto, picker, "paste", "page:"+id)
			picker = listKeys(t, proto, picker, "enter")
			assertRouteLayer(t, picker, "page_picker", 1)
			if !slices.ContainsFunc(picker.Notifications(), func(note values.Toast) bool {
				return note.Tone == "error" && strings.Contains(note.Message, errText)
			}) {
				t.Errorf("expected error containing %q, got %v", errText, picker.Notifications())
			}
			assertRouteLayer(t, listKeys(t, proto, picker, "esc"), "portal", 0)
		})
	}
}

func TestPageRouteDefaultsRoundTripThroughForm(t *testing.T) {
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	ref := values.Ref{Kind: "page", ID: "index"}
	fields := mustLoad(t, proto.Config(), ref).Fields()
	index := slices.IndexFunc(fields, func(field values.Field) bool { return field.Name == "routeDefaults" })
	if index < 0 {
		t.Fatal("routeDefaults is missing from the page fields")
	}
	edit, err := proto.UI().Open(values.Route{View: "edit", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(edit)
	for range index {
		screen = listKeys(t, proto, screen, "down")
	}
	screen = listKeys(t, proto, screen, "enter")
	field, ok := collectionRegion(t, screen).Input()
	if !ok || field.Value() != `{"kind":"task"}` {
		t.Fatalf("route defaults in editor = %q, input active = %v", field.Value(), ok)
	}
	screen = listKeys(t, proto, screen, "ctrl+u")
	screen = prototypeKey(t, proto, screen, "paste", `{"kind":"lane"}`)
	_ = listKeys(t, proto, screen, "enter")
	if err := proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	opened, err := proto.UI().Open(values.Route{View: "index"})
	if err != nil || opened.Route().Key() != "index:lane" {
		t.Fatalf("index after editing its configured defaults = %q, error = %v", opened.Route().Key(), err)
	}
}
