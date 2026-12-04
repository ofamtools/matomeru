package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// focusRow puts the page table's cursor on ref's row.
func focusRow(t *testing.T, a *App, tableID, kind string, ref core.Ref) {
	t.Helper()
	tbl := a.records(tableID, kind)
	for i, row := range tbl.Rows {
		if row.Ref != nil && *row.Ref == ref {
			tbl.SelectedIdx = i
			return
		}
	}
	t.Fatalf("no row of %v in %s", ref, tableID)
}

// fillPropForm opens the add-property form with + and submits values.
func fillPropForm(t *testing.T, a *App, d *Driver, values map[string]any) {
	t.Helper()
	d.Keys("+")
	f := a.activeForm("launch")
	if f == nil || !strings.Contains(d.Frame(), "Add property") {
		t.Fatalf("+ did not open the add-property form (modal %q, status %q)", a.Modal(), a.Status())
	}
	for k, v := range values {
		if !f.Model().SetValue(k, v) {
			t.Fatalf("the form has no %s field", k)
		}
	}
	d.Keys("ctrl+s")
	if a.Modal() != "" {
		t.Fatalf("the form stayed open: %q, status %q", a.Modal(), a.Status())
	}
}

func hasFocusableNode(n ui.ViewNode, suffix string) bool {
	if n.Focusable && strings.HasSuffix(n.ID, suffix) {
		return true
	}
	return slices.ContainsFunc(n.Children, func(c ui.ViewNode) bool { return hasFocusableNode(c, suffix) })
}

// + on a row of a user noun's index asks for a name and a value; the type
// comes from the value, the noun declares the property (schemas.json), the
// record holds the value, the columns picker offers it, a column shows it,
// and the record's Show page lists it as an editable row.
func TestPropertyAddDeclaresOnNoun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	a, d := explorerColumnsApp(t, dir, filepath.Join(t.TempDir(), "mtm.db"))
	gear, _, err := a.Store.Create(data.CreateInput{Kind: "user.gizmo", Fields: map[string]any{"title": "Gear"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	tableID := openIndex(t, a, d, "user.gizmo")
	focusRow(t, a, tableID, "user.gizmo", gear.Ref())
	fillPropForm(t, a, d, map[string]any{"name": "weight", "value": "5"})

	got, err := a.Store.Get(gear.Ref())
	if err != nil || got.MergedFields()["weight"] != int64(5) && got.MergedFields()["weight"] != float64(5) {
		t.Fatalf("Gear weight = %#v (%v)", got.MergedFields()["weight"], err)
	}
	spec, ok := a.schema("user.gizmo").Field("weight")
	if !ok || spec.Type != core.ParamInt {
		t.Fatalf("user.gizmo does not declare weight as int: %+v %v", spec, ok)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "schemas.json"))
	if !strings.Contains(string(raw), `"weight"`) {
		t.Fatalf("schemas.json does not hold weight:\n%s", raw)
	}
	if cols := pageColumns(a, tableID, "user.gizmo"); cols[len(cols)-1] != "weight" {
		t.Fatalf("weight is not shown as the last column: %v", cols)
	}
	if !slices.Contains(a.tableKeys(tableID, a.records(tableID, "user.gizmo")), "weight") {
		t.Fatal("the columns picker does not offer weight")
	}
	frame := d.Frame()
	if !strings.Contains(frame, "Weight") && !strings.Contains(frame, "weight") {
		t.Fatalf("the page shows no weight:\n%s", frame)
	}
	if !hasFocusableNode(a.View(a.State()), "weight") {
		t.Fatal("the Show page in the selection pane has no editable weight row")
	}
}

// Scope record gives one record a property its noun does not declare; a
// date value is kept as RFC 3339 text, a kind:id value as a reference, and
// with properties.addShowsColumn off the columns stay as they are.
func TestPropertyAddOnRecord(t *testing.T) {
	a, d := explorerColumnsApp(t, filepath.Join(t.TempDir(), "cfg"), filepath.Join(t.TempDir(), "mtm.db"))
	task, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "dated"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "other"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	tableID := openIndex(t, a, d, data.KindTask)
	focusRow(t, a, tableID, data.KindTask, task.Ref())
	fillPropForm(t, a, d, map[string]any{"name": "shipDay", "value": "2026-12-04", "scope": "record"})
	focusRow(t, a, tableID, data.KindTask, task.Ref())
	a.cfg.userSettings[SetPropertyAddShowsColumn] = false
	a.reloadSettings()
	before := pageColumns(a, tableID, data.KindTask)
	fillPropForm(t, a, d, map[string]any{"name": "blocker", "value": other.ID, "scope": "record"})

	got, _ := a.Store.Get(task.Ref())
	if day := got.Text("shipDay"); !strings.HasPrefix(day, "2026-12-04T") {
		t.Fatalf("shipDay = %q, want RFC 3339 text", day)
	}
	if ref, ok := got.RefField("blocker"); !ok || ref != other.Ref() {
		t.Fatalf("blocker = %#v, want a reference to %v", got.MergedFields()["blocker"], other.Ref())
	}
	if _, declared := a.schema(data.KindTask).Field("shipDay"); declared {
		t.Fatal("scope record declared shipDay on every task")
	}
	if !slices.Contains(a.nounPropertyKeys(data.KindTask), "shipDay") {
		t.Fatal("the record's own property is not offered as a column")
	}
	if cols := pageColumns(a, tableID, data.KindTask); !slices.Equal(cols, before) {
		t.Fatalf("%s=false changed the columns: %v, want %v", SetPropertyAddShowsColumn, cols, before)
	}
	if !slices.Contains(pageColumns(a, tableID, data.KindTask), "shipDay") {
		t.Fatal("with properties.addShowsColumn on, shipDay was not shown as a column")
	}
}

// properties.addScope is where the form starts: noun, or record.
func TestPropertyAddScopeSetting(t *testing.T) {
	for _, scope := range []string{propScopeNoun, propScopeRecord} {
		a, d := explorerColumnsApp(t, filepath.Join(t.TempDir(), "cfg"), filepath.Join(t.TempDir(), "mtm.db"))
		a.cfg.userSettings[SetPropertyAddScope] = scope
		a.reloadSettings()
		task, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "scoped"}}, User)
		if err != nil {
			t.Fatal(err)
		}
		tableID := openIndex(t, a, d, data.KindTask)
		focusRow(t, a, tableID, data.KindTask, task.Ref())
		fillPropForm(t, a, d, map[string]any{"name": "effort", "value": "2"})
		_, declared := a.schema(data.KindTask).Field("effort")
		if declared != (scope == propScopeNoun) {
			t.Fatalf("addScope %s: task declares effort = %v", scope, declared)
		}
		if got, _ := a.Store.Get(task.Ref()); got.MergedFields()["effort"] == nil {
			t.Fatalf("addScope %s: the record holds no effort", scope)
		}
	}
}

// A served noun takes a property the same way: declared on the noun, the
// value on the served record, offered as a column.
func TestPropertyAddServed(t *testing.T) {
	a, d := explorerColumnsApp(t, filepath.Join(t.TempDir(), "cfg"), filepath.Join(t.TempDir(), "mtm.db"))
	tableID := openIndex(t, a, d, "fake.part")
	bolt := core.Ref{Kind: "fake.part", ID: "p1"}
	focusRow(t, a, tableID, "fake.part", bolt)
	fillPropForm(t, a, d, map[string]any{"name": "finish", "value": "matte"})
	if _, declared := a.schema("fake.part").Field("finish"); !declared {
		t.Fatal("fake.part does not declare finish")
	}
	settleNouns(a)
	if !slices.Contains(pageColumns(a, tableID, "fake.part"), "finish") || !slices.Contains(a.nounPropertyKeys("fake.part"), "finish") {
		t.Fatalf("finish is not a column of parts: %v", pageColumns(a, tableID, "fake.part"))
	}
	if !strings.Contains(d.Frame(), "matte") {
		t.Fatalf("the served part does not show its finish:\n%s", d.Frame())
	}
}

// The + row is a data binding row that passes binding check.
func TestPropertyAddBindingRow(t *testing.T) {
	rows, err := loadDataBindings(bindingFiles)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rows, func(b core.Binding) bool {
		return b.Command == CmdRecordPropAdd && slices.Equal(b.Keys, []string{"+"})
	}) {
		t.Fatal("app/bindings has no + row for record.prop.add")
	}
}
