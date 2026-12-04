package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/table"
)

// The user noun the columns fixture declares in schemas.json.
const gizmoSchemas = `{"nouns": [{"kind": "user.gizmo", "title": "Gizmo", "plural": "Gizmos", "summaryField": "title",
  "fields": [{"name": "title", "type": "string"}, {"name": "size", "type": "int"}]}]}`

// servedParts is a record source for fake.part: two parts, one holding a
// "color" no schema declares.
var servedParts = RecordSourceFuncs{
	List: func(_ context.Context, kind string) ([]data.Record, error) {
		return []data.Record{
			{Kind: kind, ID: "p1", Fields: map[string]any{"title": "Bolt"}},
			{Kind: kind, ID: "p2", Fields: map[string]any{"title": "Nut", "color": "red"}},
		}, nil
	},
	Rev: func(string) int64 { return 1 },
}

// explorerColumnsApp is an app over the store file db and the config dir
// dir (schemas.json declares user.gizmo), with fake.part served by a
// source. A second call over the same paths is the app after a restart.
func explorerColumnsApp(t *testing.T, dir, db string) (*App, *Driver) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "schemas.json"), []byte(gizmoSchemas), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := data.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(store, Options{ConfigDir: dir, FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	a.Store.Registry().Register(data.Schema{Kind: "fake.part", Title: "Part", Plural: "Parts", SummaryField: "title", RecordSource: "parts",
		Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}}})
	a.RegisterRecordSource("parts", servedParts)
	return a, NewDriver(a, 140, 40)
}

// openIndex opens index:<kind> and waits for a served noun's records.
func openIndex(t *testing.T, a *App, d *Driver, kind string) string {
	t.Helper()
	run(d, CmdNounsPick, map[string]any{"kind": kind})
	settleNouns(a)
	settleNouns(a)
	if want := "index:" + kind; a.State().ActivePage != want {
		t.Fatalf("nouns.pick %s: page %q (status %q)", kind, a.State().ActivePage, a.Status())
	}
	return "index:" + kind + "/noun.table"
}

func pageColumns(a *App, tableID, kind string) []string {
	return columnKeysOf(a.records(tableID, kind).Columns)
}

// Every property of every registered noun is offered as a column: its
// field set (declared fields, the record envelope, the parent, the root,
// one field per relation), every universal property, and every prop its
// records hold that it does not declare.
func TestEveryPropertyIsAColumn(t *testing.T) {
	a, d := configured(t, filepath.Join(t.TempDir(), "mtm-cfg"))
	usage, err := a.Store.FieldUsage(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, schema := range a.Store.Registry().List() {
		offered := a.nounPropertyKeys(schema.Kind)
		want := data.UniversalFieldNames()
		for _, fd := range data.QueryFieldSet(schema) {
			want = append(want, fd.Name)
		}
		for name := range usage[schema.Kind] {
			want = append(want, name)
		}
		for _, k := range want {
			if !slices.Contains(offered, k) {
				t.Errorf("%s: property %q is not offered as a column", schema.Kind, k)
			}
		}
		// The columns picker of the noun's index page offers each of them.
		run(d, CmdNounsPick, map[string]any{"kind": schema.Kind})
		tableID := "index:" + schema.Kind + "/noun.table"
		picker := a.tableKeys(tableID, a.records(tableID, schema.Kind))
		for _, k := range offered {
			if !slices.Contains(picker, k) {
				t.Errorf("%s: the columns picker leaves out %q", schema.Kind, k)
			}
		}
	}
}

// A prop only some records hold, and no schema declares, is offered from
// the tallies kept as records are written: an archived task holds it, so
// no row of the table carries it, and it is offered all the same. A served
// noun's props come from what its source delivered.
func TestKnownPropsOfferedWithoutRows(t *testing.T) {
	a, d := explorerColumnsApp(t, filepath.Join(t.TempDir(), "cfg"), filepath.Join(t.TempDir(), "mtm.db"))
	rec, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "moody", "mood": "calm"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Store.Archive(rec.Ref(), User); err != nil {
		t.Fatal(err)
	}
	tableID := openIndex(t, a, d, data.KindTask)
	tbl := a.records(tableID, data.KindTask)
	for _, row := range tbl.Rows {
		if _, has := row.Cells["mood"]; has {
			t.Fatalf("an active row carries mood: %+v", row.Cells)
		}
	}
	if !slices.Contains(a.tableKeys(tableID, tbl), "mood") {
		t.Fatalf("mood, held by an archived task, is not offered: %v", a.tableKeys(tableID, tbl))
	}
	openIndex(t, a, d, "fake.part")
	if !slices.Contains(a.nounPropertyKeys("fake.part"), "color") {
		t.Fatalf("a served noun's undeclared color is not offered: %v", a.nounPropertyKeys("fake.part"))
	}
}

// On a built-in noun, a user noun (schemas.json) and a served noun, g ,
// adds a relation and a universal column, J reorders, enter removes, the
// choice is there after a restart, and r resets to the schema defaults.
func TestColumnsChosenPerNounPersist(t *testing.T) {
	dir, db := filepath.Join(t.TempDir(), "cfg"), filepath.Join(t.TempDir(), "mtm.db")
	a, d := explorerColumnsApp(t, dir, db)
	if _, _, err := a.Store.Create(data.CreateInput{Kind: "user.gizmo", Fields: map[string]any{"title": "Widget", "size": 3}}, User); err != nil {
		t.Fatal(err)
	}
	task, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "tagged task"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	tag, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTag, Fields: map[string]any{"name": "urgent"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Store.Relate(data.RelateInput{From: task.Ref(), Kind: data.RelTag, To: tag.Ref()}, User); err != nil {
		t.Fatal(err)
	}
	chosen := map[string][]string{}
	for _, kind := range []string{data.KindTask, "user.gizmo", "fake.part"} {
		tableID := openIndex(t, a, d, kind)
		base := pageColumns(a, tableID, kind)
		d.Keys("g", ",")
		if a.Modal() != tableColumnsModalID {
			t.Fatalf("%s: g , did not open the columns picker (modal %q)", kind, a.Modal())
		}
		for _, key := range []string{"pinStatus", "createdAt"} {
			focusColumn(t, a, key)
			d.Keys("enter")
		}
		d.Keys("K") // createdAt before pinStatus
		want := append(slices.Clone(base), "createdAt", "pinStatus")
		if got := pageColumns(a, tableID, kind); !slices.Equal(got, want) {
			t.Fatalf("%s: columns %v, want %v", kind, got, want)
		}
		focusColumn(t, a, base[0])
		d.Keys("enter")
		want = want[1:]
		if got := pageColumns(a, tableID, kind); !slices.Equal(got, want) {
			t.Fatalf("%s: after hiding %s: %v, want %v", kind, base[0], got, want)
		}
		d.Keys("esc")
		chosen[kind] = want
	}
	// A relation column shows the related record's title, not a blank or
	// its ID.
	tableID := openIndex(t, a, d, data.KindTask)
	run(d, CmdTableColumnsSet, map[string]any{"columns": "title,tag", "kind": data.KindTask})
	row := slices.IndexFunc(a.records(tableID, data.KindTask).Rows, func(r table.Row) bool { return r.Ref != nil && *r.Ref == task.Ref() })
	if row < 0 || a.records(tableID, data.KindTask).Rows[row].Cells["tag"] != "urgent" {
		t.Fatalf("the tag column of the tagged task: %+v", a.records(tableID, data.KindTask).Rows)
	}
	run(d, CmdTableColumnsSet, map[string]any{"columns": chosen[data.KindTask], "kind": data.KindTask})

	b, e := explorerColumnsApp(t, dir, db)
	for kind, want := range chosen {
		tableID := openIndex(t, b, e, kind)
		if got := pageColumns(b, tableID, kind); !slices.Equal(got, want) {
			t.Fatalf("%s after a restart: %v, want %v", kind, got, want)
		}
		e.Keys("g", ",")
		e.Keys("r")
		e.Keys("esc")
		if got := b.customColumns(kind); got != nil {
			t.Fatalf("%s: r left the columns %v", kind, got)
		}
	}
}
