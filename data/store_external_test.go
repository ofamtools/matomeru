package data

import (
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

// fakeReader serves fixed records of the kinds it holds, as the app's reader
// serves a record source's snapshot.
type fakeReader map[string][]Record

func (f fakeReader) ExternalRecords(kind string, keep func(Record) bool) ([]Record, bool) {
	recs, ok := f[kind]
	if !ok {
		return nil, false
	}
	var out []Record
	for _, r := range recs {
		if keep == nil || keep(r) {
			out = append(out, r)
		}
	}
	return out, true
}

// A served noun's Show page presents the source's current fields over the
// shadow's frozen copy (keeping the shadow's star and overrides), shows a
// record the store has no shadow of, and a back-reference section lists the
// served records pointing at the page's record.
func TestShowReadsServedRecords(t *testing.T) {
	s := openTest(t)
	s.Registry().Register(Schema{Kind: "fake.tool", Title: "Tool", Plural: "Tools", SummaryField: "title", RecordSource: "fake",
		Fields: []FieldSpec{{Name: "title", Type: core.ParamString}, {Name: "task", Type: core.ParamRef, RefKinds: []string{KindTask}}}})
	task := create(t, s, KindTask, map[string]any{"title": "Ship it"})
	elsewhere := core.Ref{Kind: KindTask, ID: "elsewhere"}
	shadow := func(id string, fields map[string]any) core.Ref {
		sourceOwned := map[string]bool{}
		for name := range fields {
			sourceOwned[name] = true
		}
		rec, _, err := s.Create(CreateInput{Kind: "fake.tool", ID: id, Fields: fields, SourceOwned: sourceOwned}, owner)
		if err != nil {
			t.Fatal(err)
		}
		return rec.Ref()
	}
	a := shadow("a", map[string]any{"title": "Old title", "task": elsewhere})
	if _, _, err := s.Star(a, owner); err != nil {
		t.Fatal(err)
	}
	// b's source points elsewhere; its local override points at the task.
	b := shadow("b", map[string]any{"title": "Overridden", "task": elsewhere})
	if _, _, err := s.Patch(PatchInput{Ref: b, Fields: map[string]any{"task": task.Ref()}}, owner); err != nil {
		t.Fatal(err)
	}
	s.SetExternalReader(fakeReader{"fake.tool": {
		{Kind: "fake.tool", ID: "a", Fields: map[string]any{"title": "New title", "task": task.Ref()}},
		{Kind: "fake.tool", ID: "b", Fields: map[string]any{"title": "Overridden", "task": elsewhere}},
		{Kind: "fake.tool", ID: "c", Fields: map[string]any{"title": "Unshadowed", "task": task.Ref()}},
		{Kind: "fake.tool", ID: "d", Fields: map[string]any{"title": "Not here", "task": elsewhere}},
	}})

	snap, err := s.LoadShowSnapshot(a)
	if err != nil {
		t.Fatal(err)
	}
	if got := snap.Record.Text("title"); got != "New title" || !snap.Record.IsStarred() {
		t.Fatalf("Show record: title %q starred %v, want the source's title over the starred shadow", got, snap.Record.IsStarred())
	}
	if link := snap.FieldLinks["task"]; link.Ref != task.Ref() || link.Record == nil {
		t.Fatalf("task link = %+v, want the source's current task", link)
	}
	if got := s.ResolveRefs([]core.Ref{a})[a].Text("title"); got != "New title" {
		t.Fatalf("resolved title = %q, want the source's", got)
	}
	if snap, err := s.LoadShowSnapshot(core.Ref{Kind: "fake.tool", ID: "c"}); err != nil || snap.Record.Text("title") != "Unshadowed" {
		t.Fatalf("a served record with no shadow: %+v, %v", snap.Record, err)
	}

	taskSnap, err := s.LoadShowSnapshot(task.Ref())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(taskSnap.Sections, func(sec ShowSection) bool { return sec.Key == "fake.tool.task" })
	if i < 0 {
		t.Fatalf("no Tools section on the task: %+v", taskSnap.Sections)
	}
	var ids []string
	for _, l := range taskSnap.Sections[i].Links {
		ids = append(ids, l.Ref.ID)
	}
	if !slices.Equal(ids, []string{"a", "b", "c"}) {
		t.Fatalf("Tools section lists %v, want a, b (local override) and c", ids)
	}
}
