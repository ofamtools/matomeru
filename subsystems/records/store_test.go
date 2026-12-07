package records

import (
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/values"
)

func testEngine(t *testing.T) *engine {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "records.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	return newEngine(store)
}

func create(t *testing.T, e *engine, kind string, fields values.Map) values.Record {
	t.Helper()
	rec, err := e.Create(kind, fields)
	if err != nil {
		t.Fatalf("create %s: %v", kind, err)
	}
	return rec
}

// graph is one task with a lane and a pane working it, a note and a
// question: the lane and the note point at the task by a reference field,
// the question at the pane, and the lane claims the pane by a relation.
type graph struct {
	task, lane, pane, note, question values.Record
}

func seed(t *testing.T, e *engine) graph {
	t.Helper()
	var g graph
	g.task = create(t, e, "task", values.Map{"title": "Ship records", "workStatus": "active", "priority": "P1"})
	g.pane = create(t, e, "pane", values.Map{"title": "worker pane", "task": g.task.Ref(), "runStatus": "running"})
	g.lane = create(t, e, "lane", values.Map{"title": "records lane", "task": g.task.Ref().String(), "laneStatus": "running"})
	g.note = create(t, e, "note", values.Map{"title": "a jot", "body": "remember the firewall", "task": g.task.Ref()})
	g.question = create(t, e, "question", values.Map{"prompt": "Which default?", "questionKind": "decision", "pane": g.pane.Ref()})
	if _, err := g.lane.Relate("claim", g.pane.Ref()); err != nil {
		t.Fatalf("relate claim: %v", err)
	}
	return g
}

func refs(set values.RecordSet) []values.Ref {
	out := make([]values.Ref, 0, set.Len())
	for _, rec := range set.Items() {
		out = append(out, rec.Ref())
	}
	return out
}

func fieldNames(fields []values.Field) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.Name
	}
	return out
}

func TestCreateAndLoad(t *testing.T) {
	e := testEngine(t)
	g := seed(t, e)
	for _, made := range []values.Record{g.task, g.lane, g.pane, g.note, g.question} {
		got, err := e.Load(made.Ref())
		if err != nil {
			t.Fatalf("load %s: %v", made.Ref(), err)
		}
		if got.Ref() != made.Ref() || got.Title() != made.Title() {
			t.Errorf("load %s = %s %q, want title %q", made.Ref(), got.Ref(), got.Title(), made.Title())
		}
		if got.Schema().Kind != made.Kind() {
			t.Errorf("%s schema kind = %q", made.Ref(), got.Schema().Kind)
		}
	}
	if got := g.task.Title(); got != "Ship records" {
		t.Errorf("task title = %q", got)
	}
	if got := g.question.Title(); got != "Which default?" {
		t.Errorf("question title (summary field) = %q", got)
	}
	if ref, ok := g.lane.Field("task").AsRef(); !ok || ref != g.task.Ref() {
		t.Errorf("lane.task written as text = %v, want %s", g.lane.Field("task").Value, g.task.Ref())
	}
	if _, err := e.Load(values.Ref{Kind: "task", ID: "missing"}); err == nil {
		t.Error("load of a missing record gave no error")
	}
}

func TestFieldsOmitNothing(t *testing.T) {
	e := testEngine(t)
	task := create(t, e, "task", values.Map{"title": "All fields", "ownExtra": "kept"})
	store := e.store
	schema, _ := store.Registry().Get("task")
	names := fieldNames(task.Fields())
	for _, f := range schema.Fields {
		if !slices.Contains(names, f.Name) {
			t.Errorf("declared field %q missing from Fields()", f.Name)
		}
	}
	for _, name := range data.UniversalFieldNames() {
		if !slices.Contains(names, name) {
			t.Errorf("universal property %q missing from Fields()", name)
		}
	}
	if !slices.Contains(names, "ownExtra") {
		t.Error("extra field missing from Fields()")
	}
	if len(names) != len(schema.Fields)+len(data.UniversalFieldNames())+1 {
		t.Errorf("Fields() has %d entries: %v", len(names), names)
	}
	for name, want := range map[string]any{
		"id": task.Ref().ID, "recordKind": "task", "starStatus": "unstarred",
		"archiveStatus": "active", "pinStatus": "unpinned", "markStatus": "unmarked", "workStatus": "todo",
	} {
		if got := task.Field(name).Value; got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	if task.Field("createdAt").IsZero() || task.Field("createdAt").Kind != values.FieldTime {
		t.Errorf("createdAt = %+v", task.Field("createdAt"))
	}
	if f := task.Field("parent"); f.Kind != values.FieldRef || f.RefKind != "task" {
		t.Errorf("parent field = %+v", f)
	}
	if f := task.Field("forAgent"); f.Kind != values.FieldBool {
		t.Errorf("forAgent kind = %q", f.Kind)
	}
}

func TestSchemaChoices(t *testing.T) {
	e := testEngine(t)
	schema, ok := e.Schema("lane")
	if !ok {
		t.Fatal("no lane schema")
	}
	def, ok := schema.FieldDef("laneStatus")
	if !ok || !def.IsChoice() {
		t.Fatalf("laneStatus def = %+v", def)
	}
	var got []string
	for _, ch := range def.PossibleValues() {
		got = append(got, ch.Value)
	}
	want := []string{"planned", "running", "review", "merged", "done", "parked", "cancelled"}
	if !slices.Equal(got, want) {
		t.Errorf("laneStatus choices = %v, want %v", got, want)
	}
	archive, _ := schema.FieldDef("archiveStatus")
	if len(archive.Choices) != 2 || archive.Choices[1].Label != "Archived" || archive.Choices[1].Tone == "" {
		t.Errorf("archiveStatus choices = %+v", archive.Choices)
	}
	if bare, ok := e.Schema("no.such.noun"); ok || len(bare.Fields) != len(data.UniversalFieldNames()) {
		t.Errorf("undeclared kind: ok=%v, %d fields", ok, len(bare.Fields))
	}
}

func TestSetAndPatch(t *testing.T) {
	e := testEngine(t)
	task := create(t, e, "task", values.Map{"title": "Before"})
	rev := e.Rev()

	sr, err := task.Set("title", "After")
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if sr.Record().Title() != "After" || sr.Rev() <= rev || sr.Rev() != e.Rev() {
		t.Errorf("set: title %q rev %d (was %d, store %d)", sr.Record().Title(), sr.Rev(), rev, e.Rev())
	}
	if !slices.Contains(sr.ChangedFields(), "title") || slices.Contains(sr.ChangedFields(), "workStatus") {
		t.Errorf("set changed = %v", sr.ChangedFields())
	}

	sr, err = sr.Record().Patch(values.Map{"workStatus": "done", "starStatus": "starred", "pinStatus": "pinned"})
	if err != nil {
		t.Fatalf("patch: %v", err)
	}
	for _, name := range []string{"workStatus", "starStatus", "pinStatus"} {
		if !slices.Contains(sr.ChangedFields(), name) {
			t.Errorf("patch changed = %v, missing %s", sr.ChangedFields(), name)
		}
	}
	got, _ := e.Load(task.Ref())
	for name, want := range map[string]string{"title": "After", "workStatus": "done", "starStatus": "starred", "pinStatus": "pinned"} {
		if got.Field(name).DisplayText() != want {
			t.Errorf("%s = %q, want %q", name, got.Field(name).DisplayText(), want)
		}
	}
	if len(got.FlagFields()) != 5 {
		t.Errorf("flag fields = %v", fieldNames(got.FlagFields()))
	}

	same, err := got.Set("title", "After")
	if err != nil || len(same.ChangedFields()) != 0 {
		t.Errorf("no-op set: changed %v err %v", same.ChangedFields(), err)
	}
}

func TestArchiveAndRestore(t *testing.T) {
	e := testEngine(t)
	task := create(t, e, "task", values.Map{"title": "Shelve me"})

	sr, err := task.Archive()
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if sr.Record().Field("archiveStatus").Value != "archived" || sr.Record().Field("archivedAt").IsZero() {
		t.Errorf("archived record = %v / %v", sr.Record().Field("archiveStatus").Value, sr.Record().Field("archivedAt").Value)
	}
	if !slices.Contains(sr.ChangedFields(), "archiveStatus") {
		t.Errorf("archive changed = %v", sr.ChangedFields())
	}
	active, _ := e.Query(values.QuerySpec{Kind: "task"})
	if active.Len() != 0 {
		t.Errorf("archived task still listed: %v", refs(active))
	}
	shelved, _ := e.Query(values.QuerySpec{Kind: "task", Where: values.Map{"archiveStatus": "archived"}})
	if shelved.Len() != 1 {
		t.Errorf("where archiveStatus=archived found %d", shelved.Len())
	}

	back, err := sr.Record().Restore()
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if back.Record().Field("archiveStatus").Value != "active" || back.Rev() <= sr.Rev() {
		t.Errorf("restored = %v rev %d after %d", back.Record().Field("archiveStatus").Value, back.Rev(), sr.Rev())
	}
}

func TestQuery(t *testing.T) {
	e := testEngine(t)
	g := seed(t, e)
	create(t, e, "task", values.Map{"title": "Alpha chore", "workStatus": "todo", "priority": "P3"})
	create(t, e, "task", values.Map{"title": "Zulu chore", "workStatus": "todo", "priority": "P2"})

	all, err := e.Query(values.QuerySpec{Kind: "task", SortBy: "title"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	var titles []string
	for _, rec := range all.Items() {
		titles = append(titles, rec.Title())
	}
	if want := []string{"Alpha chore", "Ship records", "Zulu chore"}; !slices.Equal(titles, want) {
		t.Errorf("sorted titles = %v, want %v", titles, want)
	}

	desc, _ := e.Query(values.QuerySpec{Kind: "task", SortBy: "title", Desc: true, Limit: 1})
	if first, ok := desc.First(); !ok || desc.Len() != 1 || first.Title() != "Zulu chore" {
		t.Errorf("desc limit 1 = %v", refs(desc))
	}

	todo, _ := e.Query(values.QuerySpec{Kind: "task", Where: values.Map{"workStatus": "todo"}})
	if todo.Len() != 2 {
		t.Errorf("where workStatus=todo found %d", todo.Len())
	}
	byRef, _ := e.Query(values.QuerySpec{Kind: "lane", Where: values.Map{"task": g.task.Ref()}})
	if got := refs(byRef); !slices.Equal(got, []values.Ref{g.lane.Ref()}) {
		t.Errorf("where task=ref found %v", got)
	}

	text, err := e.Query(values.QuerySpec{Kind: "task", Query: "chore", SortBy: "title", Desc: true})
	if err != nil {
		t.Fatalf("text query: %v", err)
	}
	if text.Len() != 2 || text.Items()[0].Title() != "Zulu chore" {
		t.Errorf("text query = %v", refs(text))
	}
	clause, _ := e.Query(values.QuerySpec{Query: "workStatus:active"})
	if got := refs(clause); !slices.Equal(got, []values.Ref{g.task.Ref()}) {
		t.Errorf("clause query across kinds = %v", got)
	}

	hopped, _ := e.Query(values.QuerySpec{Kind: "pane", Hops: []string{"task"}})
	if got := refs(hopped); !slices.Equal(got, []values.Ref{g.task.Ref()}) {
		t.Errorf("query with hops = %v", got)
	}
}

func TestRelatedSingleHop(t *testing.T) {
	e := testEngine(t)
	g := seed(t, e)
	for _, tc := range []struct {
		name string
		from values.Record
		hop  string
		want values.Ref
	}{
		{"relation, incoming, by other end's kind", g.pane, "lane", g.lane.Ref()},
		{"relation, outgoing, by relation kind", g.lane, "claim", g.pane.Ref()},
		{"relation, incoming, by relation kind", g.pane, "claim", g.lane.Ref()},
		{"own ref field, by target kind", g.pane, "task", g.task.Ref()},
		{"referrer field, lane.task", g.task, "lane", g.lane.Ref()},
		{"referrer field, note.task", g.task, "note", g.note.Ref()},
		{"referrer field, question.pane", g.pane, "question", g.question.Ref()},
		{"own ref field, question.pane", g.question, "pane", g.pane.Ref()},
	} {
		set := tc.from.Related(tc.hop)
		if got := refs(set); !slices.Equal(got, []values.Ref{tc.want}) {
			t.Errorf("%s: %s.Related(%q) = %v, want %s", tc.name, tc.from.Ref(), tc.hop, got, tc.want)
			continue
		}
		rec, _ := set.First()
		if anc, ok := rec.Ancestor(tc.from.Kind()); !ok || anc != tc.from.Ref() {
			t.Errorf("%s: ancestor = %v %v", tc.name, anc, ok)
		}
	}
	if set := g.task.Related("pane"); set.Len() != 1 {
		t.Errorf("task.Related(pane) = %v", refs(set))
	}
	if set := g.note.Related("lane"); !set.Empty() {
		t.Errorf("note.Related(lane) = %v, want none", refs(set))
	}
}

func TestRelatedByFieldName(t *testing.T) {
	e := testEngine(t)
	parent := create(t, e, "task", values.Map{"title": "Parent"})
	child := create(t, e, "task", values.Map{"title": "Child", "parent": parent.Ref()})
	if got := refs(child.Related("parent")); !slices.Equal(got, []values.Ref{parent.Ref()}) {
		t.Errorf("child.Related(parent) = %v", got)
	}
	if got := refs(parent.Related("task")); !slices.Equal(got, []values.Ref{child.Ref()}) {
		t.Errorf("parent.Related(task) = %v", got)
	}
}

func TestRelatedMultiHop(t *testing.T) {
	e := testEngine(t)
	g := seed(t, e)

	tasks := g.question.Related("pane", "lane", "task")
	if got := refs(tasks); !slices.Equal(got, []values.Ref{g.task.Ref()}) {
		t.Fatalf("question -> pane -> lane -> task = %v", got)
	}
	task, _ := tasks.First()
	if anc, ok := task.Ancestor("lane"); !ok || anc != g.lane.Ref() {
		t.Errorf("task ancestor lane = %v %v", anc, ok)
	}

	questions := g.task.Related("lane", "pane", "question")
	if got := refs(questions); !slices.Equal(got, []values.Ref{g.question.Ref()}) {
		t.Fatalf("task -> lane -> pane -> question = %v", got)
	}
	q, _ := questions.First()
	if anc, ok := q.Ancestor("pane"); !ok || anc != g.pane.Ref() {
		t.Errorf("question ancestor pane = %v %v", anc, ok)
	}
	// The traversed record is live: it writes through the same engine.
	sr, err := q.Set("answer", "the first one")
	if err != nil || sr.Record().Field("answer").Value != "the first one" {
		t.Errorf("set on a traversed record: %v %v", sr.Record().Field("answer").Value, err)
	}

	// Two lanes of one task reach it once.
	create(t, e, "lane", values.Map{"title": "second lane", "task": g.task.Ref()})
	lanes, _ := e.Query(values.QuerySpec{Kind: "lane"})
	if lanes.Len() != 2 || lanes.Related("task").Len() != 1 {
		t.Errorf("%d lanes reach %d tasks", lanes.Len(), lanes.Related("task").Len())
	}
}

func TestRelateAndUnrelate(t *testing.T) {
	e := testEngine(t)
	g := seed(t, e)
	other := create(t, e, "pane", values.Map{"title": "second pane"})

	sr, err := g.lane.Relate("claim", other.Ref())
	if err != nil {
		t.Fatalf("relate: %v", err)
	}
	if !slices.Equal(sr.ChangedFields(), []string{"claim"}) || sr.Rev() != e.Rev() || sr.Record().Ref() != g.lane.Ref() {
		t.Errorf("relate result: changed %v rev %d rec %s", sr.ChangedFields(), sr.Rev(), sr.Record().Ref())
	}
	if n := g.lane.Related("claim").Len(); n != 2 {
		t.Errorf("lane claims %d panes, want 2", n)
	}
	again, _ := g.lane.Relate("claim", other.Ref())
	if len(again.ChangedFields()) != 0 {
		t.Errorf("repeated relate changed %v", again.ChangedFields())
	}

	if _, err := g.lane.Unrelate("claim", other.Ref()); err != nil {
		t.Fatalf("unrelate: %v", err)
	}
	if got := refs(g.lane.Related("claim")); !slices.Equal(got, []values.Ref{g.pane.Ref()}) {
		t.Errorf("after unrelate lane claims %v", got)
	}
}

func TestAllFieldsAndPossibleValues(t *testing.T) {
	e := testEngine(t)
	seed(t, e)
	create(t, e, "task", values.Map{"title": "Second", "workStatus": "active"})
	create(t, e, "task", values.Map{"title": "Third", "workStatus": "blocked"})

	tasks, _ := e.Query(values.QuerySpec{Kind: "task"})
	names := fieldNames(tasks.AllFields())
	schema, _ := e.Schema("task")
	if !slices.Equal(names, fieldNames(schema.Fields)) {
		t.Errorf("AllFields() = %v, want the task schema's %v", names, fieldNames(schema.Fields))
	}

	counts := map[string]int{}
	var order []string
	for _, ch := range tasks.PossibleValues("workStatus") {
		counts[ch.Value] = ch.Count
		order = append(order, ch.Value)
	}
	if want := []string{"todo", "active", "blocked", "done"}; !slices.Equal(order, want) {
		t.Errorf("workStatus values = %v, want %v", order, want)
	}
	if counts["active"] != 2 || counts["blocked"] != 1 || counts["todo"] != 0 || counts["done"] != 0 {
		t.Errorf("workStatus counts = %v", counts)
	}

	mixed, _ := e.Query(values.QuerySpec{})
	if mixed.Len() != 7 {
		t.Errorf("every-kind query found %d records, want 7", mixed.Len())
	}
	union := fieldNames(mixed.AllFields())
	for _, name := range []string{"workStatus", "laneStatus", "runStatus", "body", "prompt", "archiveStatus"} {
		if !slices.Contains(union, name) {
			t.Errorf("union of fields missing %q", name)
		}
	}
	if groups := tasks.GroupBy("workStatus"); len(groups) != 2 {
		t.Errorf("GroupBy(workStatus) made %d groups", len(groups))
	}
}
