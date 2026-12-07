package subsystems_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/rendering"
	"ofam.dev/matomeru/subsystems/values"
)

func propertyFilterFixture(t *testing.T) (*subsystems.Prototype, values.Screen, values.Record) {
	t.Helper()
	_, proto := openPrototypeStore(t)
	root, err := proto.Records().Create("task", values.Map{"title": "Z Root", "workStatus": "open"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		_, err := proto.Records().Create("task", values.Map{"title": fmt.Sprintf("A child %02d", i), "parent": root.Ref(), "workStatus": "active"})
		if err != nil {
			t.Fatal(err)
		}
	}
	daily, err := proto.Records().Create("task", values.Map{"title": "Daily", "workStatus": "active", "harness": "codex-sol", "extraLate": "yes"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := daily.Set("starStatus", "starred")
	if err != nil {
		t.Fatal(err)
	}
	daily = saved.Record()
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task", SortBy: "title"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	screen = listKeys(t, proto, screen, "1")
	nav := collectionRegion(t, screen).Nav()
	if nav.Items().TotalItems() != 62 || nav.Items().Len() != 50 || slices.ContainsFunc(nav.Items().Items(), func(r values.Record) bool { return r.Ref() == daily.Ref() }) {
		t.Fatalf("fixture must put Daily past page 1: %d/%d", nav.Items().Len(), nav.Items().TotalItems())
	}
	return proto, screen, daily
}

func applyPropertyQuery(t *testing.T, proto *subsystems.Prototype, screen values.Screen, query string) values.Screen {
	t.Helper()
	screen = listKeys(t, proto, screen, "/", "ctrl+u")
	screen = prototypeKey(t, proto, screen, "paste", query)
	return listKeys(t, proto, screen, "enter")
}

func TestPropertyFilterIndexAcrossSQLitePages(t *testing.T) {
	proto, screen, daily := propertyFilterFixture(t)
	screen = applyPropertyQuery(t, proto, screen, "parent:")
	nav := collectionRegion(t, screen).Nav()
	if nav.Items().TotalItems() != 2 {
		t.Fatalf("top-level matches %d, want 2", nav.Items().TotalItems())
	}
	assertTitles(t, nav, "Z Root", "Daily")
	for _, rec := range nav.VisibleItems().Items() {
		if !rec.Field("parent").IsZero() {
			t.Fatalf("child survived: %s", rec.Title())
		}
	}
	screen = applyPropertyQuery(t, proto, screen, "parent:*")
	if nav = collectionRegion(t, screen).Nav(); nav.Items().TotalItems() != 60 || !nav.HasNextPage() {
		t.Fatal("nonempty predicate lost pages")
	}
	screen = listKeys(t, proto, screen, "pgdown")
	if nav = collectionRegion(t, screen).Nav(); nav.Items().Len() != 10 || nav.Items().TotalItems() != 60 {
		t.Fatal("predicate lost on next page")
	}
	screen = listKeys(t, proto, screen, "/", "ctrl+u")
	screen = prototypeKey(t, proto, screen, "paste", "parent:")
	screen = listKeys(t, proto, screen, "esc")
	if nav = collectionRegion(t, screen).Nav(); nav.Filter().Query != "parent:*" || nav.Items().PageNumber() != 2 {
		t.Fatal("cancel lost predicate or page")
	}
	screen = applyPropertyQuery(t, proto, screen, "workStatus:active starStatus:starred")
	nav = collectionRegion(t, screen).Nav()
	if rec, ok := nav.VisibleItems().First(); !ok || nav.Items().TotalItems() != 1 || rec.Ref() != daily.Ref() {
		t.Fatalf("conjunction mismatch: %v", nav.VisibleItems().Items())
	}
	screen = applyPropertyQuery(t, proto, screen, "parent:task:"+daily.Ref().ID)
	if collectionRegion(t, screen).Nav().Items().TotalItems() != 0 {
		t.Fatal("reference equality matched unrelated rows")
	}
	screen = listKeys(t, proto, screen, "g", "F")
	if nav = collectionRegion(t, screen).Nav(); nav.Filter().Active() || nav.Items().TotalItems() != 62 {
		t.Fatalf("clear failed: filter=%v count=%d", nav.Filter(), nav.Items().TotalItems())
	}
}

func choosePropertyRow(t *testing.T, proto *subsystems.Prototype, screen values.Screen, title string) values.Screen {
	t.Helper()
	screen = listKeys(t, proto, screen, "g", "g")
	rows := collectionRegion(t, screen).Nav().VisibleItems().Items()
	for i, rec := range rows {
		if rec.Title() != title && rec.Field("value").DisplayText() != title {
			continue
		}
		for range i {
			screen = listKeys(t, proto, screen, "j")
		}
		return listKeys(t, proto, screen, "enter")
	}
	t.Fatalf("picker missing %q among %d options", title, len(rows))
	return screen
}

func TestPropertyFilterPickerCountsChipsToggleAndClear(t *testing.T) {
	proto, origin, _ := propertyFilterFixture(t)
	screen := listKeys(t, proto, origin, "g", "f")
	if screen.Top().Z() != 1 {
		t.Fatal("filter picker did not open overlay")
	}
	fields := collectionRegion(t, screen).Nav().VisibleItems().Items()
	for _, name := range []string{"id", "recordKind", "createdAt", "updatedAt", "starStatus", "pinStatus", "markStatus", "archiveStatus", "snoozedUntil", "parent", "extraLate"} {
		if !slices.ContainsFunc(fields, func(r values.Record) bool { return r.Title() == name }) {
			t.Errorf("property omitted: %s", name)
		}
	}
	cancelled := listKeys(t, proto, screen, "esc")
	if cancelled.Top().Z() != 0 || collectionRegion(t, cancelled).Nav().Filter().Active() {
		t.Fatal("cancel changed origin")
	}
	screen = choosePropertyRow(t, proto, screen, "parent")
	rows := collectionRegion(t, screen).Nav().VisibleItems().Items()
	counts := map[string]string{}
	for _, rec := range rows {
		counts[rec.Title()] = rec.Field("count").DisplayText()
	}
	if counts["(empty)"] != "2" || counts["(non-empty)"] != "60" {
		t.Fatalf("counts must span pages: %v", counts)
	}
	screen = choosePropertyRow(t, proto, screen, "(empty)")
	nav := collectionRegion(t, screen).Nav()
	if screen.Top().Z() != 0 || nav.Items().TotalItems() != 2 || len(nav.Filter().Predicates()) != 1 {
		t.Fatal("picker did not apply empty predicate")
	}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 40}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendering.StripEscapes(frame.String()), "[parent=empty]") {
		t.Fatalf("missing filter chip:\n%s", frame.String())
	}
	screen = listKeys(t, proto, screen, "g", "f")
	screen = choosePropertyRow(t, proto, screen, "parent")
	screen = choosePropertyRow(t, proto, screen, "(empty)")
	if collectionRegion(t, screen).Nav().Filter().Active() {
		t.Fatal("selecting same predicate twice did not toggle off")
	}
	// Direct verb invocation shares the data-defined picker recipe.
	screen = commandCollection(t, proto, screen, "list.filterBy", nil)
	screen = choosePropertyRow(t, proto, screen, "workStatus")
	screen = choosePropertyRow(t, proto, screen, "active")
	screen = applyPropertyQuery(t, proto, screen, "Daily")
	if nav = collectionRegion(t, screen).Nav(); nav.Items().TotalItems() != 1 || len(nav.Filter().Predicates()) != 1 {
		t.Fatal("text and picker predicates did not compose")
	}
	screen = listKeys(t, proto, screen, "g", "F")
	if nav = collectionRegion(t, screen).Nav(); nav.Filter().Active() || nav.Items().TotalItems() != 62 {
		t.Fatal("g F did not clear text plus predicate")
	}
}

func TestPropertyFilterQueryPreservesBaseAndArchivePredicates(t *testing.T) {
	_, proto := openPrototypeStore(t)
	for _, row := range []values.Map{{"title": "base active", "workStatus": "active"}, {"title": "base open", "workStatus": "open"}, {"title": "other active", "workStatus": "active"}} {
		if _, err := proto.Records().Create("task", row); err != nil {
			t.Fatal(err)
		}
	}
	base := values.FilterSpec{Query: "base"}
	set, err := proto.Records().Query(values.QuerySpec{Kind: "task", Filter: &base, Page: values.NewPagination(1, 1)})
	if err != nil {
		t.Fatal(err)
	}
	nav := values.NewNav("Tasks", set).WithFilter(values.FilterSpec{Query: "workStatus:active"})
	if nav.Items().TotalItems() != 1 {
		t.Fatalf("base filter lost: %d", nav.Items().TotalItems())
	}
	nav = nav.ClearFilter()
	if nav.Items().TotalItems() != 2 {
		t.Fatal("clear removed base filter")
	}
	archived, err := proto.Records().Create("task", values.Map{"title": "Archived"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := archived.Set("archiveStatus", "archived"); err != nil {
		t.Fatal(err)
	}
	archiveFilter := values.FilterSpec{Query: "archiveStatus:archived"}
	archivedRows, err := proto.Records().Query(values.QuerySpec{Kind: "task", Filter: &archiveFilter, Page: values.NewPagination(1, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if archivedRows.TotalItems() != 1 {
		t.Fatalf("archive predicate was pruned before matching: %d", archivedRows.TotalItems())
	}
}

func TestPropertyFilterPickerArchiveCountsAndEmptyVocabulary(t *testing.T) {
	_, proto := openPrototypeStore(t)
	active, err := proto.Records().Create("task", values.Map{"title": "Active", "workStatus": "active"})
	if err != nil {
		t.Fatal(err)
	}
	archived, err := proto.Records().Create("task", values.Map{"title": "Archived", "archiveOnly": "present"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := archived.Set("archiveStatus", "archived"); err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index"})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	screen = listKeys(t, proto, screen, "g", "f")
	screen = choosePropertyRow(t, proto, screen, "archiveStatus")
	var found bool
	for _, row := range collectionRegion(t, screen).Nav().VisibleItems().Items() {
		if row.Field("value").DisplayText() == "archived" {
			found = true
			if row.Field("count").DisplayText() != "1" {
				t.Fatalf("archived count=%s", row.Field("count").DisplayText())
			}
		}
	}
	if !found {
		t.Fatal("archived option absent")
	}
	screen = choosePropertyRow(t, proto, screen, "archived")
	if row, ok := collectionRegion(t, screen).Selected(); !ok || row.Ref() != archived.Ref() {
		t.Fatal("picker could not select archived record")
	}
	screen = listKeys(t, proto, screen, "g", "f")
	screen = choosePropertyRow(t, proto, screen, "archiveOnly")
	screen = choosePropertyRow(t, proto, screen, "present")
	if collectionRegion(t, screen).Nav().Items().TotalItems() != 1 {
		t.Fatal("archived-only extra property candidate lost")
	}
	screen = listKeys(t, proto, screen, "g", "F")
	if row, ok := collectionRegion(t, screen).Selected(); !ok || row.Ref() != active.Ref() {
		t.Fatal("clear did not restore normal candidate scope")
	}
	screen = applyPropertyQuery(t, proto, screen, "title:missing")
	screen = listKeys(t, proto, screen, "g", "f")
	screen = choosePropertyRow(t, proto, screen, "parent")
	if screen.Top().Z() != 1 {
		t.Fatal("empty result lost schema property picker")
	}
}

func TestPropertyFilterGroupedSQLiteSourcesShareVocabulary(t *testing.T) {
	_, proto := openPrototypeStore(t)
	if _, err := proto.Records().Create("task", values.Map{"title": "With extra", "extraFacet": "present"}); err != nil {
		t.Fatal(err)
	}
	note, err := proto.Records().Create("note", values.Map{"title": "Without extra"})
	if err != nil {
		t.Fatal(err)
	}
	var groups []values.Group
	for _, kind := range []string{"task", "note"} {
		set, err := proto.Records().Query(values.QuerySpec{Kind: kind, Page: values.NewPagination(1, 1)})
		if err != nil {
			t.Fatal(err)
		}
		groups = append(groups, values.NewGroup(kind, set))
	}
	nav := values.NewGroupedNav("Both", groups...).WithFilter(values.FilterSpec{Query: "extraFacet:"})
	if selected, ok := nav.Selected(); !ok || selected.Ref() != note.Ref() || nav.VisibleItems().Len() != 1 {
		t.Fatal("group-local parser lost empty extra-property match")
	}
	options, err := nav.FilterValues("parent")
	if err != nil {
		t.Fatal(err)
	}
	if options.Len() != 1 {
		t.Fatalf("facet context diverged across groups: %d", options.Len())
	}
}
