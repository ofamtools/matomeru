package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/picker"
)

func columnsApp(t *testing.T, dir string) (*App, *Driver) {
	t.Helper()
	a, d := configured(t, dir)
	a.cfg.userSettings[SetWorkTasksLayout] = WorkTasksLayoutTable
	a.cfg.userSettings[SetWorkHierarchyLayout] = WorkHierarchyLayoutTable
	enableLegacyPagesForTest(a, SpacePanes)
	d.Keys("2")
	return a, d
}

func workColumns(a *App) []string {
	return columnKeysOf(a.records(workTable, a.kindOfTable(workTable)).Columns)
}

func run(d *Driver, id string, args map[string]any) {
	d.Send(core.CommandEvent{Command: core.Command{ID: id, Args: args, Actor: User}})
}

func focusColumn(t *testing.T, a *App, key string) {
	t.Helper()
	pm := a.activePicker(tableColumnsModalID).Model()
	i := slices.IndexFunc(pm.Filtered(), func(it picker.Item) bool { return it.ID == key })
	if i < 0 {
		t.Fatalf("columns picker has no %q: %v", key, pickerIDs(a, tableColumnsModalID))
	}
	pm.SelectedIdx = i
}

// g , opens the columns picker over every key of the table; enter and space
// show and hide, J and K reorder, r resets, and the picker stays open.
func TestTableColumnsPicker(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mtm-cfg")
	a, d := columnsApp(t, dir)
	base := workColumns(a)
	if len(base) < 2 {
		t.Fatalf("task table needs two default columns: %v", base)
	}

	d.Keys("g", ",")
	if a.Modal() != tableColumnsModalID || a.Mode() != ModePicker {
		t.Fatalf("g , did not open the columns picker: modal=%q mode=%q", a.Modal(), a.Mode())
	}
	ids := pickerIDs(a, tableColumnsModalID)
	if !slices.Equal(ids[:len(base)], base) {
		t.Fatalf("visible columns are not listed first in order: %v, want prefix %v", ids, base)
	}
	// Nothing is left out: every key the table filters on is offered.
	for _, k := range a.tableKeys(workTable, a.nav.tables[workTable]) {
		if !slices.Contains(ids, k) {
			t.Errorf("columns picker leaves out %q", k)
		}
	}
	frame := d.Frame()
	if !strings.Contains(frame, "✓ #1") || !strings.Contains(frame, "○ hidden") {
		t.Fatalf("picker shows no visible/hidden badges:\n%s", frame)
	}

	// space shows a hidden column at the end and keeps the picker open.
	focusColumn(t, a, "createdAt")
	d.Keys("space")
	if a.Modal() != tableColumnsModalID {
		t.Fatalf("toggling closed the picker: modal=%q", a.Modal())
	}
	if got, want := workColumns(a), append(slices.Clone(base), "createdAt"); !slices.Equal(got, want) {
		t.Fatalf("after showing createdAt: %v, want %v", got, want)
	}
	if it, _ := a.activePicker(tableColumnsModalID).Model().Focused(); it.ID != "createdAt" {
		t.Fatalf("cursor left the toggled column: on %q", it.ID)
	}

	// K moves it earlier, J later; the cursor follows.
	d.Keys("K")
	want := slices.Clone(base)
	want = slices.Insert(want, len(want)-1, "createdAt")
	if got := workColumns(a); !slices.Equal(got, want) {
		t.Fatalf("after K: %v, want %v", got, want)
	}
	d.Keys("J")
	if got, want := workColumns(a), append(slices.Clone(base), "createdAt"); !slices.Equal(got, want) {
		t.Fatalf("after J: %v, want %v", got, want)
	}
	d.Keys("J")
	if !strings.Contains(a.Status(), "already the last column") {
		t.Fatalf("J on the last column: status %q", a.Status())
	}

	// enter hides; the last visible column cannot be hidden.
	for _, k := range base {
		focusColumn(t, a, k)
		d.Keys("enter")
	}
	if got := workColumns(a); !slices.Equal(got, []string{"createdAt"}) {
		t.Fatalf("after hiding the defaults: %v", got)
	}
	focusColumn(t, a, "createdAt")
	d.Keys("enter")
	if got := workColumns(a); !slices.Equal(got, []string{"createdAt"}) || a.Status() != tableColumnsLastColumnMsg {
		t.Fatalf("the last column was hidden or nothing said so: %v, status %q", got, a.Status())
	}

	// The choice is in settings.json and is there on the next start.
	raw, err := os.ReadFile(filepath.Join(dir, settingsFileName))
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if got := columnKeys(saved[SetTableColumns].(map[string]any)[data.KindTask]); !slices.Equal(got, []string{"createdAt"}) {
		t.Fatalf("settings.json %s = %v", SetTableColumns, saved[SetTableColumns])
	}
	b, _ := columnsApp(t, dir)
	if got := workColumns(b); !slices.Equal(got, []string{"createdAt"}) {
		t.Fatalf("a new app did not load the saved columns: %v", got)
	}

	// r returns to the defaults and removes the setting.
	d.Keys("r")
	if got := workColumns(a); !slices.Equal(got, base) || a.Modal() != tableColumnsModalID {
		t.Fatalf("after r: %v, want %v (modal %q)", got, base, a.Modal())
	}
	if _, set := a.cfg.userSettings[SetTableColumns]; set {
		t.Fatalf("reset left %s in the settings", SetTableColumns)
	}
	if ids := pickerIDs(a, tableColumnsModalID); !slices.Equal(ids[:len(base)], base) {
		t.Fatalf("picker after reset: %v", ids)
	}
}

// The columns verbs set, toggle and reset by noun kind from anywhere.
func TestTableColumnsVerbs(t *testing.T) {
	a, d := columnsApp(t, filepath.Join(t.TempDir(), "mtm-cfg"))
	base := workColumns(a)

	run(d, CmdTableColumnsSet, map[string]any{"columns": "updatedAt, title,id", "kind": data.KindTask})
	if got := workColumns(a); !slices.Equal(got, []string{"updatedAt", "title", "id"}) {
		t.Fatalf("set: %v", got)
	}
	tbl := a.records(workTable, data.KindTask)
	if tbl.Columns[0].Title != views.FieldTitle(a.schema(data.KindTask), "updatedAt") {
		t.Fatalf("custom column title: %+v", tbl.Columns[0])
	}
	if row, ok := tbl.FocusedRow(); !ok || row.Cells["updatedAt"] == nil || row.Cells["id"] == nil {
		t.Fatalf("rows lack the cells of the custom columns: %+v", row.Cells)
	}

	run(d, CmdTableColumnsToggle, map[string]any{"column": "title"}) // the focused table's noun
	run(d, CmdTableColumnsToggle, map[string]any{"column": "kind", "table": workTable})
	if got := workColumns(a); !slices.Equal(got, []string{"updatedAt", "id", "kind"}) {
		t.Fatalf("toggle: %v", got)
	}

	// The index header says the columns are the user's.
	index := a.indexView(a.schema(data.KindTask), a.records(workTable, data.KindTask), SpaceWork, workTable)
	if !slices.ContainsFunc(index.Badges, func(b ui.Badge) bool { return strings.HasPrefix(b.Text, "cols 3/") }) {
		t.Fatalf("index header has no columns badge: %+v", index.Badges)
	}

	run(d, CmdTableColumnsReset, nil)
	if got := workColumns(a); !slices.Equal(got, base) {
		t.Fatalf("reset: %v, want %v", got, base)
	}
}

// The flags column of a custom list still obeys "index.flagsColumn".
func TestTableColumnsFlagsSetting(t *testing.T) {
	a, d := columnsApp(t, filepath.Join(t.TempDir(), "mtm-cfg"))
	run(d, CmdTableColumnsSet, map[string]any{"columns": []any{"title", views.FlagsField}, "kind": data.KindTask})
	if got := workColumns(a); !slices.Equal(got, []string{"title", views.FlagsField}) {
		t.Fatalf("flags as a chosen column: %v", got)
	}
	a.cfg.userSettings[SetFlagsColumn] = false
	a.reloadSettings()
	if got := workColumns(a); !slices.Equal(got, []string{"title"}) {
		t.Fatalf("flags column with %s off: %v", SetFlagsColumn, got)
	}
}

// nouns.pick with a kind opens the index:<kind> page of every noun in the
// registry by kind or title (through route.open), view=archived its archived
// page; the page table carries the noun's custom columns, g , works on it,
// and the rich header is a setting.
func TestNounIndexOpen(t *testing.T) {
	a, d := columnsApp(t, filepath.Join(t.TempDir(), "mtm-cfg"))
	declareContractNoun(t, a) // a user noun from schemas.json is among them
	for _, schema := range a.Store.Registry().List() {
		run(d, CmdNounsPick, map[string]any{"kind": schema.Kind})
		if want := "index:" + schema.Kind; a.State().ActivePage != want {
			t.Fatalf("nouns.pick %s: page %q, want %q (status %q)", schema.Kind, a.State().ActivePage, want, a.Status())
		}
		if d.Frame() == "" {
			t.Fatalf("nouns.pick %s drew nothing", schema.Kind)
		}
	}

	note := a.schema(data.KindNote)
	run(d, CmdNounsPick, map[string]any{"kind": strings.ToUpper(note.Plural)})
	if a.State().ActivePage != "index:"+data.KindNote {
		t.Fatalf("open by plural title: %q", a.State().ActivePage)
	}
	run(d, CmdNounsPick, map[string]any{"kind": "no-such-noun"})
	if a.State().ActivePage != "index:"+data.KindNote || !strings.Contains(a.Status(), "no noun") {
		t.Fatalf("unknown noun: page %q status %q", a.State().ActivePage, a.Status())
	}
	run(d, CmdNounsPick, map[string]any{"kind": data.KindNote, "view": "archived"})
	if a.State().ActivePage != "archived:"+data.KindNote {
		t.Fatalf("view=archived: page %q", a.State().ActivePage)
	}
	run(d, CmdNounsPick, nil)
	if a.Modal() != "nouns" {
		t.Fatalf("nouns.pick without a kind did not open the nouns picker: %q", a.Modal())
	}
	d.Keys("esc")

	run(d, CmdNounsPick, map[string]any{"kind": data.KindTask, "view": WorkTasksLayoutTree})
	if a.State().ActivePage != "index:"+data.KindTask || a.workLayoutFor(data.KindTask) != WorkTasksLayoutTree {
		t.Fatalf("view=tree: page %q layout %q", a.State().ActivePage, a.workLayoutFor(data.KindTask))
	}
	run(d, CmdNounsPick, map[string]any{"kind": data.KindTask, "view": WorkTasksLayoutTable})

	// The index:<kind> page table: the noun's custom columns, g , and the rich header.
	run(d, CmdNounsPick, map[string]any{"kind": data.KindNote})
	pageTable := "index:" + data.KindNote + "/noun.table"
	run(d, CmdTableColumnsSet, map[string]any{"columns": "title,id", "kind": data.KindNote})
	if got := columnKeysOf(a.records(pageTable, data.KindNote).Columns); !slices.Equal(got, []string{"title", "id"}) {
		t.Fatalf("index:note page table columns: %v", got)
	}
	d.Keys("g", ",")
	if a.Modal() != tableColumnsModalID {
		t.Fatalf("g , on index:note did not open the columns picker: modal %q focus %q", a.Modal(), a.Focus())
	}
	d.Keys("esc")
	hasColumnsHint := func() bool {
		index := a.indexView(a.schema(data.KindNote), a.records(pageTable, data.KindNote), "index:note/noun.index", pageTable)
		return slices.ContainsFunc(index.Actions, func(h ui.ActionHint) bool { return h.Command == CmdTableColumnsPick && h.Key == "g ," })
	}
	if !hasColumnsHint() {
		t.Fatal("the rich index header has no g , hint")
	}
	if !strings.Contains(d.Frame(), "cols 2/") {
		t.Fatalf("the index:note page header has no columns badge:\n%s", d.Frame())
	}
	a.cfg.userSettings[SetNounIndexRichHeader] = false
	a.reloadSettings()
	if hasColumnsHint() {
		t.Fatalf("%s=false still draws the rich header", SetNounIndexRichHeader)
	}
}

// The data binding rows of the columns verbs pass mtm binding check.
func TestTableColumnsBindingCheck(t *testing.T) {
	rep, err := CheckBindings("")
	if err != nil || len(rep.Errors) != 0 {
		t.Fatalf("CheckBindings: err %v, errors %+v", err, rep.Errors)
	}
	rows, err := loadDataBindings(bindingFiles)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{CmdTableColumnsPick, CmdColumnsPickerMoveUp, CmdColumnsPickerMoveDown, CmdColumnsPickerReset} {
		if !slices.ContainsFunc(rows, func(b core.Binding) bool { return b.Command == id }) {
			t.Errorf("app/bindings has no row for %s", id)
		}
	}
}

// The Panes rail shows the user's columns of the pane noun too.
func TestTableColumnsRail(t *testing.T) {
	a, d := columnsApp(t, filepath.Join(t.TempDir(), "mtm-cfg"))
	kind := a.kindOfTable(railTable)
	if kind != data.KindPane {
		t.Fatalf("the rail lists %q", kind)
	}
	base := columnKeysOf(a.rail().Columns)
	run(d, CmdTableColumnsToggle, map[string]any{"column": "updatedAt", "table": railTable})
	want := append(slices.Clone(base), "updatedAt")
	if got := columnKeysOf(a.rail().Columns); !slices.Equal(got, want) {
		t.Fatalf("rail columns after toggle: %v, want %v", got, want)
	}
	run(d, CmdTableColumnsReset, map[string]any{"kind": kind})
	if got := columnKeysOf(a.rail().Columns); !slices.Equal(got, base) {
		t.Fatalf("rail columns after reset: %v, want %v", got, base)
	}
}
