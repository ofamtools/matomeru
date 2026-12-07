package checklists_test

import (
	"encoding/json"
	"errors"
	"html"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/checklists"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/values"
)

func openPrototype(t *testing.T) *subsystems.Prototype {
	t.Helper()
	dir := t.TempDir()
	nouns := filepath.Join(dir, "nouns")
	checkError(t, os.Mkdir(nouns, 0o755))
	for _, name := range []string{"checklist.json", "checklist_item.json"} {
		raw, err := os.ReadFile(filepath.Join("..", "config", "nouns", name))
		checkError(t, err)
		checkError(t, os.WriteFile(filepath.Join(nouns, name), raw, 0o644))
	}
	cfg, err := config.New(dir)
	checkError(t, err)
	store, err := data.Open(filepath.Join(dir, "checklists.db"))
	checkError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	// Install typed schemas from the same bundle data the prototype loads.
	for _, kind := range []string{"checklist", "checklist_item"} {
		noun, err := cfg.Load(values.Ref{Kind: "noun", ID: kind})
		checkError(t, err)
		raw, err := json.Marshal(noun.Raw())
		checkError(t, err)
		var schema data.Schema
		checkError(t, json.Unmarshal(raw, &schema))
		if problems := data.ValidateSchema(schema); len(problems) > 0 {
			t.Fatalf("invalid %s schema: %v", kind, problems)
		}
		store.Registry().Register(data.NormalizeSchema(schema))
	}
	return subsystems.NewConfiguredPrototype(store, nil, cfg)
}

func checkError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertRollup(t *testing.T, reader values.GraphReader, c checklists.Checklist, done, total int, status string) {
	t.Helper()
	progress := c.Progress()
	if progress.DoneCount() != done || progress.TotalCount() != total || progress.RemainingCount() != total-done {
		t.Fatalf("snapshot progress = %s, want %d/%d", progress.Label(), done, total)
	}
	rec, err := reader.Load(c.Ref())
	checkError(t, err)
	if rec.Field("doneCount").DisplayText() != strconv.Itoa(done) || rec.Field("totalCount").DisplayText() != strconv.Itoa(total) || rec.Field("status").DisplayText() != status {
		t.Fatalf("stored rollup = %v, want %d/%d %s", rec.Raw(), done, total, status)
	}
}

func assertTitles(t *testing.T, items checklists.ChecklistItems, want ...string) {
	t.Helper()
	got := make([]string, 0, len(items))
	for _, item := range items {
		got = append(got, item.Title())
	}
	if !slices.Equal(got, want) {
		t.Fatalf("item titles = %v, want %v", got, want)
	}
}

func TestChecklistLifecycle(t *testing.T) {
	proto := openPrototype(t)
	r := proto.Records()
	task, err := r.Create("task", values.Map{"title": "Release"})
	checkError(t, err)
	pane, err := r.Create("pane", values.Map{"title": "Release pane"})
	checkError(t, err)
	r = r.In(values.NewScope(r.DB()).With("task", task.Ref()).With("pane", pane.Ref()))
	reader, creator := r.Reader(), r.Creator()
	bus := events.New()
	// A subscriber can read the persisted rollup without reentering a locked engine.
	set := checklists.New(reader, creator.(values.RecordWriter), creator, bus)
	var completed []values.Ref
	bus.Subscribe("checklist.completed", func(ev events.Event) {
		opened, err := set.Open(ev.Subject)
		checkError(t, err)
		if !opened.IsDone() || values.Args(ev.Payload).Int("doneCount", 0) != opened.Progress().DoneCount() {
			t.Fatalf("completion payload = %v, progress = %s", ev.Payload, opened.Progress().Label())
		}
		completed = append(completed, ev.Subject)
	})
	c, err := set.Create(checklists.ChecklistSpec{Title: "Deploy", Items: []checklists.ItemSpec{
		{Title: "Build", Checked: true}, {Title: "Test"},
	}})
	checkError(t, err)
	other, err := set.Create(checklists.ChecklistSpec{Title: "Publish", OwnerKind: "agent", Items: []checklists.ItemSpec{{Title: "Notes", Checked: true}}})
	checkError(t, err)
	if c.OwnerKind() != "shared" || other.OwnerKind() != "agent" {
		t.Fatalf("owners = %q, %q", c.OwnerKind(), other.OwnerKind())
	}
	rec, err := reader.Load(c.Ref())
	checkError(t, err)
	if rec.Related("task").Len() != 1 || rec.Related("pane").Len() != 1 {
		t.Fatal("checklist lost the task or pane from its creation scope")
	}
	_, err = rec.Relate("related", other.Items()[0].Ref())
	checkError(t, err)
	if _, err := c.ToggleItem(other.Items()[0].ID()); err == nil {
		t.Fatal("a cross-linked item could be toggled from another checklist")
	}
	rows, err := set.Query(values.QuerySpec{Kind: "task"})
	checkError(t, err)
	if rows.Len() != 2 {
		t.Fatalf("query returned %d checklists, want 2", rows.Len())
	}
	assertRollup(t, reader, c, 1, 2, "active")
	assertRollup(t, reader, other, 1, 1, "done")

	build, test := c.Items()[0], c.Items()[1]
	test, err = test.Check()
	checkError(t, err)
	_, err = test.Check()
	checkError(t, err)
	done, err := set.Open(c.Ref())
	checkError(t, err)
	assertRollup(t, reader, done, 2, 2, "done")
	_, err = test.Uncheck()
	checkError(t, err)
	c, err = c.ToggleItem(test.ID())
	checkError(t, err)
	assertRollup(t, reader, c, 2, 2, "done")
	if want := []values.Ref{other.Ref(), c.Ref(), c.Ref()}; !slices.Equal(completed, want) {
		t.Fatalf("completion subjects = %v, want %v", completed, want)
	}
	var topics []string
	for _, event := range bus.History() {
		topics = append(topics, event.Topic)
	}
	if want := []string{
		"checklist.created", "checklist.created", "checklist.completed",
		"checklist.item_toggled", "checklist.completed", "checklist.item_toggled",
		"checklist.item_toggled", "checklist.completed",
	}; !slices.Equal(topics, want) {
		t.Fatalf("event topics = %v, want %v", topics, want)
	}

	c, ship, err := c.AddItem(checklists.ItemSpec{Title: "Ship"})
	checkError(t, err)
	assertRollup(t, reader, c, 2, 3, "active")
	ship, err = ship.Rename("Ship package")
	checkError(t, err)
	ship, err = ship.Assign("release team")
	checkError(t, err)
	_, err = ship.Annotate("wait for approval")
	checkError(t, err)
	c, err = c.AnnotateItem(build.ID(), "built from main")
	checkError(t, err)
	c, err = c.ReorderItem(ship.ID(), 0)
	checkError(t, err)
	c, err = set.Open(c.Ref())
	checkError(t, err)
	assertTitles(t, c.Items(), "Ship package", "Build", "Test")
	for index, item := range c.Items() {
		if item.Order() != index {
			t.Fatalf("item %s order = %d, want %d", item.Ref(), item.Order(), index)
		}
	}
	if item, ok := c.Item(ship.ID()); !ok || item.Notes() != "wait for approval" || item.Assignee() != "release team" {
		t.Fatal("reloaded item lost its notes or assignee")
	}
	if item, ok := c.Item(build.ID()); !ok || item.Notes() != "built from main" {
		t.Fatal("checklist annotation did not persist")
	}
	c, err = c.RemoveItem(ship.ID())
	checkError(t, err)
	assertRollup(t, reader, c, 2, 2, "done")
	removed, err := reader.Load(ship.Ref())
	checkError(t, err)
	if removed.Field("archiveStatus").DisplayText() != "archived" {
		t.Fatal("removed item history was not archived")
	}
	c, err = c.Archive()
	checkError(t, err)
	assertRollup(t, reader, c, 2, 2, "archived")
	rows, err = set.Query(values.QuerySpec{})
	checkError(t, err)
	if rows.Len() != 1 || rows.Items()[0].Ref() != other.Ref() {
		t.Fatalf("active query after archive = %v", rows.Items())
	}
	c, err = c.Restore()
	checkError(t, err)
	assertRollup(t, reader, c, 2, 2, "done")
	assertTitles(t, c.Items(), "Build", "Test")
}

func TestChecklistItemViews(t *testing.T) {
	r := openPrototype(t).Records()
	creator := r.Creator()
	set := checklists.New(r.Reader(), creator.(values.RecordWriter), creator, nil)
	c, err := set.Create(checklists.ChecklistSpec{
		Title: `<script>"Deploy"</script>`, Description: "Follow <guide>",
		Items: []checklists.ItemSpec{
			{Title: "Verify", Notes: `run <cmd> & check logs`, Assignee: "agent"},
			{Title: "Build", Checked: true, Assignee: "human"},
			{Title: "Publish", Assignee: "agent"},
		},
	})
	checkError(t, err)
	if checklists.Progress(c).Label() != "1/3 (33%)" {
		t.Fatalf("progress label = %q", checklists.Progress(c).Label())
	}
	assertTitles(t, checklists.Filter(c, "cLg").Items(), "Verify")
	assertTitles(t, checklists.Remaining(c), "Verify", "Publish")
	assertTitles(t, checklists.Sort(c, "title", true), "Verify", "Publish", "Build")
	assertTitles(t, checklists.NewFilter(c).OnlyChecked().Items(), "Build")
	assertTitles(t, checklists.NewFilter(c).AssignedTo("agent").Items(), "Verify", "Publish")
	view := checklists.NewFilter(c).Highlight("logs").SortBy("title", false).GroupBy("assignee")
	highlighted := view.Items()
	assertTitles(t, highlighted, "Build", "Publish", "Verify")
	if highlighted[0].IsHighlighted() || highlighted[1].IsHighlighted() || !highlighted[2].IsHighlighted() || c.Items()[0].IsHighlighted() {
		t.Fatal("highlight changed the snapshot or marked the wrong row")
	}
	groups := view.Groups()
	if len(groups) != 2 || groups[0].Key() != "human" || groups[1].Key() != "agent" {
		t.Fatalf("group keys = %v", groups)
	}
	assertTitles(t, groups[1].Items(), "Publish", "Verify")
	assertTitles(t, c.Items(), "Verify", "Build", "Publish")

	itemHTML := highlighted[2].ToHTML()
	if !strings.Contains(itemHTML, `data-highlighted="true"`) || !strings.Contains(itemHTML, html.EscapeString(highlighted[2].Notes())) || strings.Contains(itemHTML, "<cmd>") {
		t.Fatalf("item HTML = %s", itemHTML)
	}
	itemsHTML := c.Items().ToHTML()
	doc := c.ToHTML()
	for _, part := range []string{
		"<!doctype html>", itemsHTML, c.Items()[0].ToHTML(), html.EscapeString(c.Title()),
		html.EscapeString(c.Description()), `max="3" value="1"`, "1/3 (33%)", "+ Add item", `<template data-item-template>`,
		"data-filter", "data-highlight", "data-group", "data-sort", "function updateProgress", ".checklist-items {",
	} {
		if !strings.Contains(doc, part) {
			t.Errorf("checklist HTML is missing %q", part)
		}
	}
	if strings.Contains(doc, c.Title()) || strings.Contains(doc, "<dialog") {
		t.Fatal("checklist HTML interpolated raw content or used a dialog")
	}
}

func TestChecklistPageEnter(t *testing.T) {
	proto := openPrototype(t)
	r := proto.Records()
	creator := r.Creator()
	set := checklists.New(r.Reader(), creator.(values.RecordWriter), creator, nil)
	c, err := set.Create(checklists.ChecklistSpec{Title: "Release", Items: []checklists.ItemSpec{{Title: "Review"}}})
	checkError(t, err)
	page, err := proto.UI().Open(values.Route{View: "checklists"})
	checkError(t, err)
	regions := page.Regions()
	if len(regions) != 2 || regions[0].Kind() != values.RegionList || regions[1].Follows() != regions[0].ID() || regions[1].ViewKey() != "show" {
		t.Fatalf("checklist split regions = %v", regions)
	}
	screen, frame, _, err := proto.Step(proto.UI().Mount(page), values.KeyEvent{Key: "enter"}, values.RenderTarget{
		Surface: values.SurfaceText, Size: values.Size{Width: 160, Height: 30},
	})
	checkError(t, err)
	opened := screen.Top().Page()
	route := opened.Route()
	if route.View != "checklist_items" || route.Ref == nil || *route.Ref != c.Ref() {
		t.Fatalf("Enter opened %+v, want items of %s", route, c.Ref())
	}
	focus, _ := opened.FocusedRegion()
	if selected, ok := focus.Selected(); !ok || selected.Ref() != c.Items()[0].Ref() || !strings.Contains(frame.String(), "Review") {
		t.Fatalf("checklist items did not render in the focused region: %s", frame.String())
	}
}

var writeFailed = errors.New("injected checklist write failure")

type failingCreator struct {
	values.RecordCreator
}

func (c failingCreator) Create(kind string, fields values.Map) (values.Record, error) {
	if fields["title"] == "Fail creation" {
		return values.Record{}, writeFailed
	}
	return c.RecordCreator.Create(kind, fields)
}

type failingRollup struct {
	values.RecordWriter
}

func (w failingRollup) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	if fields["doneCount"] != nil {
		return values.SaveResult{}, writeFailed
	}
	return w.RecordWriter.Patch(ref, fields)
}

func TestChecklistCompensatesFailedWrites(t *testing.T) {
	r := openPrototype(t).Records()
	reader, creator := r.Reader(), r.Creator()
	writer := creator.(values.RecordWriter)
	bus := events.New()
	set := checklists.New(reader, writer, failingCreator{creator}, bus)
	_, err := set.Create(checklists.ChecklistSpec{Title: "Failed checklist", Items: []checklists.ItemSpec{
		{Title: "First item"}, {Title: "Fail creation"},
	}})
	if !errors.Is(err, writeFailed) || len(bus.History()) != 0 {
		t.Fatalf("failed initial write = %v, events = %v", err, bus.History())
	}
	for _, kind := range []string{"checklist", "checklist_item"} {
		rows, err := reader.Query(values.QuerySpec{Kind: kind})
		checkError(t, err)
		archived, err := reader.Query(values.QuerySpec{Kind: kind, Where: values.Map{"archiveStatus": "archived"}})
		checkError(t, err)
		if rows.Len() != 0 || archived.Len() != 1 {
			t.Fatalf("%s after failed creation = %d active, %d archived", kind, rows.Len(), archived.Len())
		}
	}

	c, err := set.Create(checklists.ChecklistSpec{Title: "Open", Items: []checklists.ItemSpec{{Title: "Continue"}}})
	checkError(t, err)
	broken := checklists.New(reader, failingRollup{writer}, creator, bus)
	c, err = broken.Open(c.Ref())
	checkError(t, err)
	if _, err := c.ToggleItem(c.Items()[0].ID()); !errors.Is(err, writeFailed) {
		t.Fatalf("toggle with failed rollup = %v", err)
	}
	if _, _, err := c.AddItem(checklists.ItemSpec{Title: "Discard"}); !errors.Is(err, writeFailed) {
		t.Fatalf("add with failed rollup = %v", err)
	}
	if _, err := c.Archive(); !errors.Is(err, writeFailed) {
		t.Fatalf("archive with failed rollup = %v", err)
	}
	c, err = set.Open(c.Ref())
	checkError(t, err)
	assertTitles(t, c.Items(), "Continue")
	assertRollup(t, reader, c, 0, 1, "active")
	rows, err := set.Query(values.QuerySpec{})
	checkError(t, err)
	if rows.Len() != 1 || len(bus.History()) != 1 {
		t.Fatalf("failed rollups left %d active checklists and %d recorded events", rows.Len(), len(bus.History()))
	}
}

func TestConcurrentAddsFromOneSnapshot(t *testing.T) {
	r := openPrototype(t).Records()
	creator := r.Creator()
	set := checklists.New(r.Reader(), creator.(values.RecordWriter), creator, nil)
	c, err := set.Create(checklists.ChecklistSpec{Title: "Concurrent checklist"})
	checkError(t, err)
	assertRollup(t, r.Reader(), c, 0, 0, "active")
	var adds sync.WaitGroup
	for range 6 {
		adds.Go(func() {
			if _, _, err := c.AddItem(checklists.ItemSpec{Title: "Ready", Checked: true}); err != nil {
				t.Error(err)
			}
		})
	}
	adds.Wait()
	c, err = set.Open(c.Ref())
	checkError(t, err)
	assertRollup(t, r.Reader(), c, 6, 6, "done")
	for index, item := range c.Items() {
		if item.Order() != index {
			t.Fatalf("item %s order = %d, want %d", item.Ref(), item.Order(), index)
		}
	}
}
