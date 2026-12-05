package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/table"
)

// nounApp is an app over the store file db and the config dir dir, with
// g n opening the Explorer page; a second call over the same paths is the
// app after a restart.
func nounApp(t *testing.T, dir, db string) (*App, *Driver) {
	t.Helper()
	store, err := data.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(store, Options{ConfigDir: dir, FS: smokeFS()})
	if err != nil || len(a.Warnings) != 0 {
		t.Fatalf("New: %v, warnings %v", err, a.Warnings)
	}
	setSettingForTest(t, a, SetExplorerGnOpens, "page")
	return a, NewDriver(a, 140, 40)
}

func nounPaths(t *testing.T) (dir, db string) {
	t.Helper()
	return filepath.Join(t.TempDir(), "cfg"), filepath.Join(t.TempDir(), "mtm.db")
}

// contractNoun is the user noun the per-noun contract tests (the filter
// script on every noun's list, nouns.pick on every noun) run on beside the
// built-in ones.
const contractNoun = "user.contract"

// declareContractNoun declares contractNoun in a schemas.json of its own
// over a's registry, the way a user's config declares a noun.
func declareContractNoun(t *testing.T, a *App) {
	t.Helper()
	src := config.SchemaSourceFor(t.TempDir(), a.Store.Registry())
	err := src.Update(func(cfg *config.SchemaOverlayFile) {
		cfg.Nouns = append(cfg.Nouns, data.Schema{Kind: contractNoun, Title: "Contract", Plural: "Contracts", SummaryField: "title",
			Fields: []data.FieldSpec{{Name: "title", Type: core.ParamString}, {Name: "size", Type: core.ParamInt}}})
	})
	if err != nil {
		t.Fatal(err)
	}
}

// userNouns is what schemas.json holds.
func userNouns(t *testing.T, dir string) config.SchemaOverlayFile {
	t.Helper()
	cfg, err := config.LoadSchemas(dir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func hasUserNoun(cfg config.SchemaOverlayFile, kind string) bool {
	return slices.ContainsFunc(cfg.Nouns, func(s data.Schema) bool { return s.Kind == kind })
}

// checkNounScaffold proves a noun defined a moment ago has what every noun
// has, with no restart: its index opens, a record is created, starred,
// found by the index filter and by global search, put in a list, run
// through context.extract and archived; a property and a ref property are
// declared from a record, and the new property shows as a column.
func checkNounScaffold(t *testing.T, a *App, d *Driver, kind string) core.Ref {
	t.Helper()
	tableID := openIndex(t, a, d, kind)
	runCmd(d, "record.new", map[string]any{"kind": kind, "submit": true,
		"defaults": map[string]any{"title": "Zephyr gear https://github.com/o/r/issues/9"}})
	rec, err := a.Store.GetByField(kind, "title", "Zephyr gear https://github.com/o/r/issues/9")
	if err != nil {
		t.Fatalf("%s: record.new made no record (status %q): %v", kind, a.Status(), err)
	}
	ref := rec.Ref()
	settleNouns(a)

	d.Send(core.CommandEvent{Command: core.Command{ID: "record.star", Target: &ref, Actor: User}})
	if !starred(t, a, ref) {
		t.Fatalf("%s: record.star did not star it (status %q)", kind, a.Status())
	}

	tbl := a.records(tableID, kind)
	tbl.Query = "zephyr"
	if !slices.ContainsFunc(tbl.Filtered(), func(r table.Row) bool { return r.Ref != nil && *r.Ref == ref }) {
		t.Fatalf("%s: the index filter does not find the record", kind)
	}
	tbl.Query = ""

	task := mkRec(t, a, data.KindTask, map[string]any{"title": "owner task"})
	settleNouns(a)
	focusRow(t, a, tableID, kind, ref)
	fillPropForm(t, a, d, map[string]any{"name": "weight", "value": "5"})
	if spec, ok := a.schema(kind).Field("weight"); !ok || spec.Type != core.ParamInt {
		t.Fatalf("%s: + did not declare weight (status %q): %+v", kind, a.Status(), spec)
	}
	focusRow(t, a, tableID, kind, ref)
	fillPropForm(t, a, d, map[string]any{"name": "owner", "value": data.RefText(task.Ref())})
	if spec, ok := a.schema(kind).Field("owner"); !ok || spec.Type != core.ParamRef {
		t.Fatalf("%s: + did not declare owner as a ref (status %q): %+v", kind, a.Status(), spec)
	}
	if got, _ := a.Store.Get(ref); got == nil {
		t.Fatalf("%s: record lost", kind)
	} else if owner, ok := got.RefField("owner"); !ok || owner != task.Ref() {
		t.Fatalf("%s: owner = %#v", kind, got.MergedFields()["owner"])
	}
	if cols := pageColumns(a, tableID, kind); !slices.Contains(cols, "weight") {
		t.Fatalf("%s: weight is not a column: %v", kind, cols)
	}
	// A generic property verb works on the property declared a moment ago.
	d.Send(core.CommandEvent{Command: core.Command{ID: "record.prop.set", Target: &ref,
		Args: map[string]any{"prop": "weight", "value": "7"}, Actor: User}})
	if got, _ := a.Store.Get(ref); got == nil || data.Text(got.MergedFields()["weight"]) != "7" {
		t.Fatalf("%s: record.prop.set weight=7: %#v (status %q)", kind, got.MergedFields()["weight"], a.Status())
	}

	runCmd(d, CmdSearchGlobal, map[string]any{"query": "zephyr"})
	if hits := globalSearchHits(t, a); !slices.Contains(hits, data.RefText(ref)) {
		t.Fatalf("%s: global search does not find it: %v", kind, hits)
	}
	d.Keys("esc", "esc")

	runCmd(d, "list.new", map[string]any{"name": "Kit for " + kind})
	list, err := a.Store.GetByField("list", "name", "Kit for "+kind)
	if err != nil {
		t.Fatalf("%s: list.new: %v", kind, err)
	}
	runCmd(d, "record.list.add", map[string]any{"list": data.RefText(list.Ref()), "over": data.RefText(ref)})
	if !slices.Contains(listMembers(t, a, list.Ref(), 1), ref) {
		t.Fatalf("%s: the list does not hold the record (status %q)", kind, a.Status())
	}

	d.Send(core.CommandEvent{Command: core.Command{ID: CmdContextExtract, Target: &ref, Actor: User}})
	if !strings.Contains(a.Status(), "extracted 1 from record") {
		t.Fatalf("%s: context.extract: status %q", kind, a.Status())
	}

	a.Shell.State = a.Engine.Step(a.State(), nil, core.CommandEvent{Command: core.Command{ID: "record.archive", Target: &ref, Actor: User}}).State
	if got, _ := a.Store.Get(ref); got == nil || !got.IsArchived() {
		t.Fatalf("%s: record.archive did not archive it (status %q)", kind, a.Status())
	}
	return ref
}

// n on the Explorer (index:noun) opens the noun noun's new-record form;
// submitting it defines the noun in schemas.json and the noun works at
// once and after a restart. A kind that exists writes nothing: the form
// names it, and submitting again opens it.
func TestNounFromExplorerNewRecord(t *testing.T) {
	dir, db := nounPaths(t)
	a, d := nounApp(t, dir, db)
	d.Keys("g", "n")
	settleNouns(a)
	if a.Space() != "index:noun" {
		t.Fatalf("g n: on %q", a.Space())
	}
	d.Keys("n")
	fm := a.activeForm("form")
	if fm == nil {
		t.Fatalf("n on the Explorer opened no form (modal %q, status %q)", a.Modal(), a.Status())
	}
	fm.SetValue("kind", "Field Kit")
	fm.SetValue("title", "Field kit")
	fm.SetValue("plural", "Field kits")
	d.Keys("ctrl+s")
	if a.Modal() != "" {
		t.Fatalf("ctrl+s left modal %q (status %q)", a.Modal(), a.Status())
	}
	if sc, ok := a.Store.Registry().Get("field-kit"); !ok || sc.Plural != "Field kits" || sc.SummaryField != "title" {
		t.Fatalf("the noun is not registered as field-kit: %+v (status %q)", sc, a.Status())
	}
	if !hasUserNoun(userNouns(t, dir), "field-kit") {
		t.Fatal("schemas.json does not hold field-kit")
	}
	gear := checkNounScaffold(t, a, d, "field-kit")

	// The same kind again: nothing is written, the form names the noun that
	// exists, and a second submit opens it.
	runCmd(d, "record.new", map[string]any{"kind": kindNoun}) // what n on the Explorer runs
	if fm = a.activeForm("form"); fm == nil {
		t.Fatalf("record.new noun opened no form (space %q modal %q status %q)", a.Space(), a.Modal(), a.Status())
	}
	fm.SetValue("kind", "field kit")
	d.Keys("ctrl+s")
	if a.Modal() != "form" || !strings.Contains(a.Status(), "exists already") || fm.Model().Errors["kind"] == "" {
		t.Fatalf("a taken kind: modal %q status %q errors %v", a.Modal(), a.Status(), fm.Model().Errors)
	}
	if n := len(userNouns(t, dir).Nouns); n != 1 {
		t.Fatalf("schemas.json holds %d nouns after a taken kind, want 1", n)
	}
	d.Keys("ctrl+s")
	if shown, ok := a.showingOnPage(a.State()); a.Modal() != "" || !ok || shown != (core.Ref{Kind: kindNoun, ID: "field-kit"}) {
		t.Fatalf("submitting again: modal %q shows %v %v (space %q)", a.Modal(), shown, ok, a.Space())
	}

	// After a restart over the same config and store the noun and its
	// records are there.
	b, e := nounApp(t, dir, db)
	if _, ok := b.Store.Registry().Get("field-kit"); !ok {
		t.Fatal("field-kit is gone after a restart")
	}
	if _, ok := b.schema("field-kit").Field("weight"); !ok {
		t.Fatal("weight is gone after a restart")
	}
	openIndex(t, b, e, "field-kit")
	if got, err := b.Store.Get(gear); err != nil || !got.IsArchived() || !got.IsStarred() {
		t.Fatalf("the record after a restart: %+v %v", got, err)
	}
}

// schema.noun.add is the same act as creating a noun record: it takes the
// initial properties, the noun works at once, and u takes it back.
func TestNounFromVerb(t *testing.T) {
	dir, db := nounPaths(t)
	a, d := nounApp(t, dir, db)
	runCmd(d, CmdSchemaNounAdd, map[string]any{"kind": "recipe", "title": "Recipe", "plural": "Recipes",
		"fields": []any{map[string]any{"name": "servings", "type": "int"}}})
	sc, ok := a.Store.Registry().Get("recipe")
	if _, has := sc.Field("servings"); !ok || !has {
		t.Fatalf("schema.noun.add: %+v (status %q)", sc, a.Status())
	}
	if _, err := a.Store.Get(core.Ref{Kind: kindNoun, ID: "recipe"}); err != nil {
		t.Fatalf("schema.noun.add made no noun record: %v", err)
	}
	checkNounScaffold(t, a, d, "recipe")

	// A taken kind writes nothing and opens the noun that has it.
	runCmd(d, CmdSchemaNounAdd, map[string]any{"kind": "Task"})
	if shown, ok := a.showingOnPage(a.State()); !ok || shown != (core.Ref{Kind: kindNoun, ID: data.KindTask}) || !strings.Contains(a.Status(), "exists already") {
		t.Fatalf("schema.noun.add task: shows %v %v, status %q", shown, ok, a.Status())
	}
	if _, overridden := userNouns(t, dir).Override[data.KindTask]; overridden {
		t.Fatal("a taken kind wrote the task noun")
	}

	runCmd(d, CmdSchemaNounAdd, map[string]any{"kind": "scratch"})
	if _, ok := a.Store.Registry().Get("scratch"); !ok {
		t.Fatalf("scratch not added (status %q)", a.Status())
	}
	runCmd(d, "store.undo", nil)
	if _, ok := a.Store.Registry().Get("scratch"); ok || hasUserNoun(userNouns(t, dir), "scratch") {
		t.Fatalf("u did not take the noun back (status %q)", a.Status())
	}
}

// An agent defines a noun through MCP data.create of the noun noun, and the
// app's noun works at once.
func TestNounFromMCP(t *testing.T) {
	dir, db := nounPaths(t)
	a, d := nounApp(t, dir, db)
	raw := json.RawMessage(`{"kind":"noun","fields":{"kind":"sensor","title":"Sensor","plural":"Sensors"}}`)
	if _, err := mcpui.NewDataTools(a.Store).Call(t.Context(), core.Actor{Kind: "agent", ID: "t"}, mcpui.ToolCreate, raw); err != nil {
		t.Fatal(err)
	}
	if !hasUserNoun(userNouns(t, dir), "sensor") {
		t.Fatal("MCP data.create of a noun did not write schemas.json")
	}
	checkNounScaffold(t, a, d, "sensor")
}

// Editing a noun record changes the noun: a user noun's entry, a built-in
// noun's override; notes stay on the record; archiving keeps the noun and
// its records; a kind cannot be renamed through the kind field.
func TestNounRecordEdits(t *testing.T) {
	dir, db := nounPaths(t)
	a, d := nounApp(t, dir, db)
	runCmd(d, CmdSchemaNounAdd, map[string]any{"kind": "gizmo"})
	d.Keys("g", "n") // the Explorer reads the noun records, as a Show page edit has
	settleNouns(a)
	gizmo := core.Ref{Kind: kindNoun, ID: "gizmo"}
	patch := func(ref core.Ref, fields map[string]any) error {
		_, _, err := a.Store.Patch(data.PatchInput{Ref: ref, Fields: fields}, User)
		return err
	}
	if err := patch(gizmo, map[string]any{"title": "Gizmo", "plural": "Gizmos", "notes": "kept on the record"}); err != nil {
		t.Fatal(err)
	}
	if sc, _ := a.Store.Registry().Get("gizmo"); sc.Title != "Gizmo" || sc.Plural != "Gizmos" {
		t.Fatalf("edit of a user noun's record: %+v", sc)
	}
	if rec, _ := a.Store.Get(gizmo); rec.MergedFields()["notes"] != "kept on the record" {
		t.Fatalf("notes = %#v", rec.MergedFields()["notes"])
	}
	taskNoun := core.Ref{Kind: kindNoun, ID: data.KindTask}
	if err := patch(taskNoun, map[string]any{"icon": "✓"}); err != nil {
		t.Fatal(err)
	}
	if sc, _ := a.Store.Registry().Get(data.KindTask); sc.Icon != "✓" || userNouns(t, dir).Override[data.KindTask]["icon"] != "✓" {
		t.Fatalf("edit of a built-in noun's record: icon %q, override %v", sc.Icon, userNouns(t, dir).Override)
	}
	if err := patch(gizmo, map[string]any{"kind": "widget"}); err == nil {
		t.Fatal("writing another kind into a noun's kind field renamed nothing and said nothing")
	}
	item := mkRec(t, a, "gizmo", map[string]any{"title": "one"})
	if _, _, err := a.Store.Archive(gizmo, User); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.Store.Registry().Get("gizmo"); !ok {
		t.Fatal("archiving the noun's record dropped the noun")
	}
	if rec, err := a.Store.Get(item.Ref()); err != nil || rec.IsArchived() {
		t.Fatalf("archiving the noun touched its records: %+v %v", rec, err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "schemas.json")); !strings.Contains(string(raw), `"gizmo"`) {
		t.Fatalf("schemas.json lost gizmo:\n%s", raw)
	}
}
