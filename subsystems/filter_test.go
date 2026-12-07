package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/rendering"
	"ofam.dev/matomeru/subsystems/values"
)

func TestPaletteQueryBar(t *testing.T) {
	_, proto := openPrototypeStore(t)
	screen := collectionFixture(t, proto)
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 40}}
	step := func(key, text string) {
		t.Helper()
		next, _, _, err := proto.Step(screen, values.KeyEvent{Key: key, Text: text}, target)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		screen = next
	}
	showBar := func(label, value string) values.Nav {
		t.Helper()
		r := collectionRegion(t, screen)
		assertQueryBar(t, proto, screen, target, label, value)
		return r.Nav()
	}

	step(":", ":")
	all := showBar("", "").VisibleItems().Len()
	step("/", "/")
	showBar("Filter · substring /", "")
	step("paste", "appqut")
	if n := showBar("Filter · substring /", "appqut").VisibleItems().Len(); n != 0 {
		t.Fatalf("substring kept %d rows for a noncontiguous query", n)
	}
	step("tab", "")
	fuzzy := showBar("Filter · fuzzy /", "appqut")
	if !slices.ContainsFunc(fuzzy.VisibleItems().Items(), func(r values.Record) bool { return r.Title() == "app.quit" }) {
		t.Fatal("fuzzy mode did not match app.quit")
	}
	step("tab", "")
	if n := showBar("Filter · regex /", "appqut").VisibleItems().Len(); n != 0 {
		t.Fatalf("regex kept %d rows for a noncontiguous query", n)
	}

	step("ctrl+u", "")
	step("paste", "[")
	invalid := showBar("Filter · regex /", "[")
	literal := invalid.Filter()
	literal.Mode = values.MatchSubstring
	if want := invalid.Items().Filter(literal).Len(); invalid.VisibleItems().Len() != want {
		t.Fatalf("invalid regex kept %d rows, literal match kept %d", invalid.VisibleItems().Len(), want)
	}
	step("backspace", "")
	showBar("Filter · regex /", "")

	const regex = `^app\.quit$`
	step("paste", regex)
	filtered := showBar("Filter · regex /", regex)
	assertTitles(t, filtered, "app.quit")
	step("shift+tab", "")
	search := showBar("Search · regex /", regex)
	matches := search.MatchIndices()
	if search.VisibleItems().Len() != all || !slices.Equal(matches, []int{search.Window().Cursor}) {
		t.Fatalf("search kept %d of %d rows, matches=%v, cursor=%d", search.VisibleItems().Len(), all, matches, search.Window().Cursor)
	}
	assertSelection(t, search, "app.quit")
	table := tableNode(t, proto, screen, collectionRegion(t, screen).ID())
	rows := collectionTableRows(t, table)
	if !slices.ContainsFunc(rows, func(row collectionTableRow) bool {
		return row.Tone == "match" && len(row.Cells) > 0 && row.Cells[0] == "app.quit"
	}) {
		t.Fatal("search match lacks its highlight in the projected picker")
	}
	step("shift+tab", "")
	assertTitles(t, showBar("Filter · regex /", regex), "app.quit")
	step("tab", "")
	showBar("Filter · substring /", regex)
	step("ctrl+u", "")
	step("backspace", "")
	if n := showBar("", "").VisibleItems().Len(); n != all || screen.ActiveRoute().View != "palette" {
		t.Fatalf("empty backspace left %d of %d rows in %s", n, all, screen.ActiveRoute().View)
	}

	step("g", "g")
	step("/", "/")
	showBar("Search · substring /", "")
	step("backspace", "")
	showBar("", "")
}

func TestConfirmQuitUsesSharedQueryBar(t *testing.T) {
	_, proto := openPrototypeStore(t)
	confirm := listKeys(t, proto, collectionFixture(t, proto), "ctrl+q")
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 100, Height: 30}}
	assertQueryBar(t, proto, confirm, target, "", "")
	confirm = listKeys(t, proto, confirm, "/")
	assertQueryBar(t, proto, confirm, target, "Filter · substring /", "")
}

func assertQueryBar(t *testing.T, proto *subsystems.Prototype, screen values.Screen, target values.RenderTarget, wantLabel, wantValue string) {
	t.Helper()
	tree := proto.UI().Project(screen)
	frame, err := proto.Rendering().Paint(tree, target)
	if err != nil {
		t.Fatal(err)
	}
	plain := rendering.StripEscapes(frame.String())
	var inputs int
	var labelID, labelTone, focusKind string
	var inputValue any
	for _, node := range tree.Nodes() {
		switch node.Kind {
		case "input":
			inputs++
		case "picker":
			t.Fatalf("picker still owns a second query bar in %s", screen.ActiveRoute().View)
		}
		if node.ID == frame.FocusID() {
			focusKind, inputValue = node.Kind, node.Props["value"]
		}
		if strings.HasSuffix(node.ID, "/query-label") {
			labelID, labelTone = node.ID, node.Tone
		}
	}
	if strings.Contains(plain, "❯") {
		t.Fatalf("unexpected picker query prompt in frame\n%s", plain)
	}
	if wantLabel == "" {
		if inputs != 0 || labelID != "" || focusKind != "table" {
			t.Fatalf("idle picker inputs=%d, label=%q, focus=%s", inputs, labelID, focusKind)
		}
		return
	}
	if inputs != 1 || focusKind != "input" || inputValue != wantValue || labelTone != "accent" {
		t.Fatalf("active picker inputs=%d, focus=%s, value=%v, chrome tone=%q", inputs, focusKind, inputValue, labelTone)
	}
	wantText := strings.TrimSpace(wantLabel + " " + wantValue)
	if !strings.Contains(plain, wantText) || strings.Count(plain, wantLabel) != 1 {
		t.Fatalf("expected exactly one bar with %q\n%s", wantText, plain)
	}
	labelBox, labelOK := frame.Layout().RectOf(labelID)
	inputBox, inputOK := frame.Layout().RectOf(frame.FocusID())
	if !labelOK || !inputOK || labelBox.Y != inputBox.Y || labelBox.X+labelBox.W != inputBox.X {
		t.Fatalf("chrome box %+v should immediately precede input box %+v", labelBox, inputBox)
	}
	if wantValue != "" && !strings.Contains(frame.String(), wantLabel+"\x1b") {
		t.Fatalf("expected a terminal style change after the chrome %q", wantLabel)
	}
}

func TestQueryFilterModesApplyAcrossPages(t *testing.T) {
	_, proto := openPrototypeStore(t)
	for _, title := range []string{"Alpha", "Beta Rover", "Beta Runner"} {
		if _, err := proto.Records().Create("task", values.Map{"title": title}); err != nil {
			t.Fatal(err)
		}
	}
	items, err := proto.Records().Query(values.QuerySpec{Kind: "task", SortBy: "title", Page: values.NewPagination(1, 1)})
	if err != nil {
		t.Fatal(err)
	}
	nav := values.NewNav("Tasks", items).WithQueryFilter().WithFilter(values.FilterSpec{Field: "title"})
	region := values.NewRegion(values.RegionSpec{ID: "list", Kind: values.RegionList, ViewKey: "table", Nav: nav})
	screen := proto.UI().Mount(values.NewPage(values.PageSpec{ID: "fixture", Regions: []values.Region{region}}))
	screen = listKeys(t, proto, screen, "/")
	screen = prototypeKey(t, proto, screen, "paste", "btr")
	if n := collectionRegion(t, screen).Nav().Items().TotalItems(); n != 0 {
		t.Fatalf("substring yielded %d rows for btr", n)
	}
	screen = listKeys(t, proto, screen, "tab", "enter")
	nav = collectionRegion(t, screen).Nav()
	assertTitles(t, nav, "Beta Rover")
	if nav.Items().TotalItems() != 2 || !nav.HasNextPage() {
		t.Fatalf("first page has %d of %d rows, next page %v", nav.Items().Len(), nav.Items().TotalItems(), nav.HasNextPage())
	}
	screen = listKeys(t, proto, screen, "pgdown")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Beta Runner")

	screen = listKeys(t, proto, screen, "/", "ctrl+u", "backspace")
	nav = collectionRegion(t, screen).Nav()
	assertTitles(t, nav, "Beta Runner")
	if nav.Filter().Query != "btr" || nav.Items().PageNumber() != 2 {
		t.Fatalf("cancel restored query %q on page %d", nav.Filter().Query, nav.Items().PageNumber())
	}
}
