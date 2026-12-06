package subsystems_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/values"
)

func newGraphRecords(t *testing.T) *records.Records {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "graph.db"))
	if err != nil {
		t.Fatalf("data.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return records.New(store)
}

func mustCreate(t *testing.T, recs *records.Records, kind string, fields values.Map) values.Record {
	t.Helper()
	rec, err := recs.Create(kind, fields)
	if err != nil {
		t.Fatalf("create %s: %v", kind, err)
	}
	return rec
}

// wantSingular fails unless from has exactly the record want one hop away.
func wantSingular(t *testing.T, from values.Record, want values.Record) {
	t.Helper()
	got, ok := from.Singular(want.Kind())
	if !ok || got.Ref() != want.Ref() {
		t.Errorf("%s.Singular(%q) = %s, %v; want %s", from.Ref(), want.Kind(), got.Ref(), ok, want.Ref())
	}
}

// wantRelated fails unless from.Related(kind) is exactly the records want.
func wantRelated(t *testing.T, from values.Record, kind string, want ...values.Record) {
	t.Helper()
	var got, wanted []string
	for _, rec := range from.Related(kind).Items() {
		got = append(got, rec.Ref().String())
	}
	for _, rec := range want {
		wanted = append(wanted, rec.Ref().String())
	}
	slices.Sort(got)
	slices.Sort(wanted)
	if !slices.Equal(got, wanted) {
		t.Errorf("%s.Related(%q) = %v, want %v", from.Ref(), kind, got, wanted)
	}
}

// agentRun is a pane with one session, one turn and the turn's children,
// each created with nothing but its immediate parent.
type agentRun struct {
	agent, model, prompt, pane, session, turn values.Record
	toolCall, thinking, response              values.Record
}

func seedAgentRun(t *testing.T, recs *records.Records) agentRun {
	t.Helper()
	var r agentRun
	r.agent = mustCreate(t, recs, "agent", values.Map{"title": "claude"})
	r.model = mustCreate(t, recs, "model", values.Map{"title": "model one"})
	r.prompt = mustCreate(t, recs, "prompt", values.Map{"title": "do the thing"})
	r.pane = mustCreate(t, recs, "pane", values.Map{"title": "worker", "agent": r.agent.Ref()})
	r.session = mustCreate(t, recs, "session", values.Map{"title": "s1", "pane": r.pane.Ref(), "model": r.model.Ref()})
	// The turn takes its session and its prompt from the ambient scope.
	inSession := recs.In(values.NewScope("default").With("session", r.session.Ref()).With("prompt", r.prompt.Ref()))
	r.turn = mustCreate(t, inSession, "turn", values.Map{"title": "t1"})
	// Children name their parent three ways: the scope, the "parent" field,
	// and a field named after the parent kind.
	r.toolCall = mustCreate(t, recs.In(values.NewScope("").With("turn", r.turn.Ref())), "tool_call", values.Map{"title": "tc1"})
	r.thinking = mustCreate(t, recs, "thinking", values.Map{"title": "th1", "parent": r.turn.Ref()})
	r.response = mustCreate(t, recs, "response", values.Map{"title": "r1", "turn": r.turn.Ref().String()})
	return r
}

func TestImplicitGraphAgentHierarchy(t *testing.T) {
	recs := newGraphRecords(t)
	r := seedAgentRun(t, recs)

	for _, child := range []values.Record{r.toolCall, r.thinking, r.response} {
		for _, ancestor := range []values.Record{r.turn, r.session, r.pane, r.model, r.agent, r.prompt} {
			wantSingular(t, child, ancestor)
		}
	}
	wantSingular(t, r.turn, r.session)
	wantSingular(t, r.turn, r.pane)
	wantSingular(t, r.session, r.pane)

	// Reverse lookups are derived and always a RecordSet.
	for _, ancestor := range []values.Record{r.turn, r.session, r.pane, r.model, r.agent, r.prompt} {
		wantRelated(t, ancestor, "tool_call", r.toolCall)
		wantRelated(t, ancestor, "thinking", r.thinking)
		wantRelated(t, ancestor, "response", r.response)
	}
	wantRelated(t, r.pane, "session", r.session)
	wantRelated(t, r.session, "turn", r.turn)

	// The schema carries the 1-line config, declared on the child only.
	if s := r.toolCall.Schema(); s.Parent != "turn" || len(s.Refs) != 0 {
		t.Errorf("tool_call schema parent=%q refs=%v, want parent turn", s.Parent, s.Refs)
	}
	if s := r.turn.Schema(); s.Parent != "session" || !slices.Equal(s.Refs, []string{"prompt", "model"}) {
		t.Errorf("turn schema parent=%q refs=%v", s.Parent, s.Refs)
	}
}

func TestImplicitGraphProjectTaskLane(t *testing.T) {
	recs := newGraphRecords(t)
	project := mustCreate(t, recs, "project", values.Map{"title": "matomeru"})
	task := mustCreate(t, recs, "task", values.Map{"title": "graph", "project": project.Ref()})
	lane := mustCreate(t, recs, "lane", values.Map{"title": "impl", "task": task.Ref()})

	wantSingular(t, task, project)
	wantSingular(t, lane, task)
	wantSingular(t, lane, project)
	wantRelated(t, project, "task", task)
	wantRelated(t, project, "lane", lane)
	wantRelated(t, task, "lane", lane)
}

func TestImplicitGraphNeverGuessesOnMany(t *testing.T) {
	recs := newGraphRecords(t)
	r := seedAgentRun(t, recs)
	taskA := mustCreate(t, recs, "task", values.Map{"title": "A"})
	taskB := mustCreate(t, recs, "task", values.Map{"title": "B"})
	for _, task := range []values.Record{taskA, taskB} {
		if _, err := r.turn.Relate("touches", task.Ref()); err != nil {
			t.Fatalf("relate turn to %s: %v", task.Ref(), err)
		}
	}
	toolCall := mustCreate(t, recs, "tool_call", values.Map{"title": "tc-many", "parent": r.turn.Ref()})

	if got, ok := toolCall.Singular("task"); ok {
		t.Errorf("tool_call.Singular(task) = %s, want none (the turn touches 2 tasks)", got.Ref())
	}
	wantRelated(t, toolCall, "task")
	if got, ok := r.turn.Singular("task"); ok {
		t.Errorf("turn.Singular(task) = %s, want none (2 tasks)", got.Ref())
	}
	wantRelated(t, r.turn, "task", taskA, taskB)
	// The singular ancestors are still inherited.
	wantSingular(t, toolCall, r.session)
	wantSingular(t, toolCall, r.pane)

	// One task is singular: the next child inherits it.
	turn2 := mustCreate(t, recs, "turn", values.Map{"title": "t-one", "session": r.session.Ref()})
	if _, err := turn2.Relate("touches", taskA.Ref()); err != nil {
		t.Fatalf("relate: %v", err)
	}
	wantSingular(t, mustCreate(t, recs, "tool_call", values.Map{"parent": turn2.Ref()}), taskA)
}

func TestImplicitGraphHistoryIsImmutable(t *testing.T) {
	recs := newGraphRecords(t)
	r := seedAgentRun(t, recs)

	// The pane rotates to a second session on a second model.
	model2 := mustCreate(t, recs, "model", values.Map{"title": "model two"})
	scope := values.NewScope("default").With("pane", r.pane.Ref()).With("model", model2.Ref())
	session2 := mustCreate(t, recs.In(scope), "session", values.Map{"title": "s2"})
	scope = scope.With("session", session2.Ref())
	turn2 := mustCreate(t, recs.In(scope), "turn", values.Map{"title": "t2"})
	toolCall2 := mustCreate(t, recs.In(scope.With("turn", turn2.Ref())), "tool_call", values.Map{"title": "tc2"})

	reload := func(rec values.Record) values.Record {
		t.Helper()
		got, err := recs.Load(rec.Ref())
		if err != nil {
			t.Fatalf("load %s: %v", rec.Ref(), err)
		}
		return got
	}
	// Past activity keeps the session and model it ran under.
	for _, past := range []values.Record{reload(r.turn), reload(r.toolCall), reload(r.thinking)} {
		wantSingular(t, past, r.session)
		wantSingular(t, past, r.model)
		wantSingular(t, past, r.pane)
	}
	// New activity gets the new ones.
	for _, fresh := range []values.Record{turn2, toolCall2} {
		wantSingular(t, fresh, session2)
		wantSingular(t, fresh, model2)
		wantSingular(t, fresh, r.pane)
	}
	wantRelated(t, r.session, "tool_call", r.toolCall)
	wantRelated(t, session2, "tool_call", toolCall2)
	wantRelated(t, r.pane, "tool_call", r.toolCall, toolCall2)
	wantRelated(t, r.pane, "session", r.session, session2)
	if got, ok := reload(r.pane).Singular("session"); ok {
		t.Errorf("pane.Singular(session) = %s, want none (2 sessions)", got.Ref())
	}
}

func TestHierarchyIsLiveConfig(t *testing.T) {
	recs := newGraphRecords(t)
	table := recs.Hierarchy()
	if table["tool_call"].Parent != "turn" || table["lane"].Parent != "task" {
		t.Fatalf("default hierarchy = %+v", table)
	}
	// A returned table is a copy: editing it changes nothing.
	table["tool_call"] = values.HierarchySpec{Kind: "tool_call", Parent: "pane"}
	if recs.Hierarchy()["tool_call"].Parent != "turn" {
		t.Error("editing Hierarchy()'s result changed the live table")
	}

	// A new noun is one line: its parent and the refs it originates.
	recs.SetHierarchy("review", "lane", []string{"model"})
	recs.SetPath("review", "owner", []string{"lane", "task"})
	if got := recs.Hierarchy()["review"]; got.Parent != "lane" || !slices.Equal(got.Refs, []string{"model"}) || !slices.Equal(got.Paths["owner"], []string{"lane", "task"}) {
		t.Errorf("review hierarchy = %+v", got)
	}
	task := mustCreate(t, recs, "task", values.Map{"title": "T"})
	lane := mustCreate(t, recs, "lane", values.Map{"title": "L", "task": task.Ref()})
	model := mustCreate(t, recs, "model", values.Map{"title": "M"})
	review := mustCreate(t, recs.In(values.NewScope("").With("lane", lane.Ref()).With("model", model.Ref())), "review", values.Map{"title": "R"})
	wantSingular(t, review, lane)
	wantSingular(t, review, task)
	wantSingular(t, review, model)
	if got, ok := review.Singular("owner"); !ok || got.Ref() != task.Ref() {
		t.Errorf("review.Singular(owner) = %s, %v; want %s by path", got.Ref(), ok, task.Ref())
	}
	wantRelated(t, task, "review", review)
}

func TestScope(t *testing.T) {
	var zero values.Scope
	if !zero.Empty() || zero.DB() != "" || len(zero.All()) != 0 {
		t.Errorf("zero scope = %+v", zero)
	}
	pane := values.Ref{Kind: "pane", ID: "p1"}
	scope := zero.InDB("archive").With("pane", pane)
	if got, ok := scope.Ref("pane"); !ok || got != pane || scope.DB() != "archive" || scope.Empty() {
		t.Errorf("scope = %+v", scope)
	}
	if _, ok := zero.Ref("pane"); ok {
		t.Error("With changed the scope it was called on")
	}
	scope.All()["pane"] = values.Ref{}
	if got, _ := scope.Ref("pane"); got != pane {
		t.Error("editing All()'s result changed the scope")
	}
	if cleared := scope.With("pane", values.Ref{}); len(cleared.Kinds()) != 0 {
		t.Errorf("clearing left %v", cleared.Kinds())
	}
}

func TestQueryResultProvenance(t *testing.T) {
	recs := newGraphRecords(t)
	for i := range 60 {
		mustCreate(t, recs, "note", values.Map{"title": fmt.Sprintf("note %02d", i)})
	}
	spec := values.QuerySpec{Kind: "note", SortBy: "title", Page: &values.Pagination{}}
	res, err := recs.Execute(spec)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.DB() != values.DefaultKey || res.Query().Kind != "note" || res.Query().SortBy != "title" {
		t.Errorf("provenance db=%q query=%+v", res.DB(), res.Query())
	}
	if res.Rev() <= 0 || res.ExecutedAt().IsZero() || res.Duration() <= 0 {
		t.Errorf("rev=%d at=%v took=%v", res.Rev(), res.ExecutedAt(), res.Duration())
	}
	page, paged := res.Pagination()
	if !paged || !res.IsPaged() || page.PageNumber() != 1 || page.TotalItems() != 60 {
		t.Errorf("pagination = %+v, paged %v", page, paged)
	}
	if res.Len() != values.DefaultPageSize || res.Records().Len() != res.Len() || len(res.Items()) != res.Len() || res.Empty() {
		t.Errorf("len = %d", res.Len())
	}
	if first, ok := res.First(); !ok || first.Title() != "note 00" {
		t.Errorf("first = %q", first.Title())
	}

	second, err := res.Page(2, 25)
	if err != nil {
		t.Fatalf("Page(2, 25): %v", err)
	}
	if p, _ := second.Pagination(); p.PageNumber() != 2 || p.MaxSize() != 25 || second.Len() != 25 || second.DB() != res.DB() {
		t.Errorf("page 2 = %+v len %d", p, second.Len())
	}
	if first, _ := second.First(); first.Title() != "note 25" {
		t.Errorf("page 2 starts at %q", first.Title())
	}
	if got := second.Query().Page; got == nil || got.PageNumber() != 2 {
		t.Errorf("page 2's query does not name page 2: %+v", got)
	}
	third, err := second.NextPage()
	if err != nil || third.Len() != 10 {
		t.Fatalf("NextPage: len %d, %v", third.Len(), err)
	}
	if _, err := third.NextPage(); err == nil {
		t.Error("NextPage after the last page gave no error")
	}
	if back, err := third.PrevPage(); err != nil || back.Len() != 25 {
		t.Errorf("PrevPage: len %d, %v", back.Len(), err)
	}
	if _, err := res.PrevPage(); err == nil {
		t.Error("PrevPage on page 1 gave no error")
	}

	// Requery runs the same spec on the same database and sees new rows.
	mustCreate(t, recs, "note", values.Map{"title": "note 99"})
	again, err := res.Requery()
	if err != nil {
		t.Fatalf("Requery: %v", err)
	}
	if p, _ := again.Pagination(); p.TotalItems() != 61 || again.Rev() <= res.Rev() || again.ExecutedAt().Before(res.ExecutedAt()) {
		t.Errorf("requery total=%d rev %d -> %d", p.TotalItems(), res.Rev(), again.Rev())
	}

	// An unpaged query has no pager and holds every row.
	all, err := recs.Execute(values.QuerySpec{Kind: "note"})
	if _, paged := all.Pagination(); err != nil || paged || all.IsPaged() || all.Len() != 61 {
		t.Errorf("unpaged: len %d paged %v err %v", all.Len(), paged, err)
	}
}

func refTexts(refs []values.Ref) []string {
	out := make([]string, len(refs))
	for i, ref := range refs {
		out[i] = ref.String()
	}
	slices.Sort(out)
	return out
}

func TestLineageIsFlatAndOutgoingOnly(t *testing.T) {
	recs := newGraphRecords(t)
	r := seedAgentRun(t, recs)
	reload := func(rec values.Record) values.Record {
		t.Helper()
		got, err := recs.Load(rec.Ref())
		if err != nil {
			t.Fatalf("load %s: %v", rec.Ref(), err)
		}
		return got
	}

	want := refTexts([]values.Ref{r.turn.Ref(), r.session.Ref(), r.pane.Ref(), r.model.Ref(), r.agent.Ref(), r.prompt.Ref()})
	if got := refTexts(reload(r.toolCall).Lineage()); !slices.Equal(got, want) {
		t.Errorf("tool_call lineage = %v, want %v", got, want)
	}
	// Nothing that points AT a record is in its lineage.
	for _, rec := range []values.Record{reload(r.turn), reload(r.session), reload(r.pane)} {
		for _, ref := range rec.Lineage() {
			if slices.Contains([]string{"tool_call", "thinking", "response"}, ref.Kind) || ref == rec.Ref() {
				t.Errorf("%s lineage holds %s", rec.Ref(), ref)
			}
		}
	}
	if got := refTexts(reload(r.pane).Lineage()); !slices.Equal(got, []string{r.agent.Ref().String()}) {
		t.Errorf("pane lineage = %v, want only its agent", got)
	}
}

// memoryNoun is a value object that lives only in memory: no store, no
// reader. It tracks refs as its own outgoing references.
func memoryNoun(self values.Ref, tracks ...values.Ref) values.Record {
	return values.NewRecord(self, values.Schema{Kind: self.Kind}, nil, nil, nil).WithLineage(tracks...)
}

func mkRef(kind, id string) values.Ref { return values.Ref{Kind: kind, ID: id} }

// merged renders a MergeLineage result as "kind:id@depth", in its order.
func merged(items []values.LineageItem) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = fmt.Sprintf("%s@%d", item.Ref(), item.Depth())
	}
	return out
}

func TestMergeLineageClosestDepthWins(t *testing.T) {
	// session tracks model:opus itself; the turn tracks model:sonnet itself
	// and has the session's opus one generation up.
	session := memoryNoun(mkRef("session", "s1"), mkRef("pane", "p1"), mkRef("model", "opus"))
	turn := memoryNoun(mkRef("turn", "t1"), mkRef("session", "s1"), mkRef("model", "sonnet")).
		WithTrackedLineage(values.NewLineageItem(mkRef("pane", "p1"), 1), values.NewLineageItem(mkRef("model", "opus"), 1))

	cases := []struct {
		name      string
		childKind string
		direct    []values.Ref
		inherited [][]values.LineageItem
		want      []string
	}{
		{
			// (a) a turn made from (session[model:opus], prompt, model:haiku).
			name: "direct beats inherited", childKind: "turn",
			direct:    []values.Ref{session.Ref(), mkRef("prompt", "pr1"), mkRef("model", "haiku")},
			inherited: [][]values.LineageItem{session.TrackedLineage()},
			want:      []string{"model:haiku@0", "pane:p1@1", "prompt:pr1@0", "session:s1@0"},
		},
		{
			name: "depth 1 beats depth 2", childKind: "tool_call",
			direct:    []values.Ref{turn.Ref()},
			inherited: [][]values.LineageItem{turn.TrackedLineage()},
			want:      []string{"model:sonnet@1", "pane:p1@2", "session:s1@1", "turn:t1@0"},
		},
		{
			name: "same-depth tie is skipped", childKind: "report",
			direct: []values.Ref{mkRef("task", "1"), mkRef("task", "2")},
			inherited: [][]values.LineageItem{
				memoryNoun(mkRef("task", "1"), mkRef("project", "A"), mkRef("owner", "o")).TrackedLineage(),
				memoryNoun(mkRef("task", "2"), mkRef("project", "B"), mkRef("owner", "o")).TrackedLineage(),
			},
			want: []string{"owner:o@1"},
		},
		{
			// (b) a sub-subtask under a subtask: its own kind is never
			// inherited, the project is.
			name: "self kind skipped", childKind: "task",
			direct: []values.Ref{mkRef("task", "sub")},
			inherited: [][]values.LineageItem{
				memoryNoun(mkRef("task", "sub"), mkRef("task", "root")).
					WithTrackedLineage(values.NewLineageItem(mkRef("project", "A"), 1)).TrackedLineage(),
			},
			want: []string{"project:A@2"},
		},
	}
	for _, tc := range cases {
		if got := merged(values.MergeLineage(tc.childKind, tc.direct, tc.inherited...)); !slices.Equal(got, tc.want) {
			t.Errorf("%s: merged = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestStoredLineageClosestDepthWins(t *testing.T) {
	recs := newGraphRecords(t)
	r := seedAgentRun(t, recs) // session s1 on r.model
	haiku := mustCreate(t, recs, "model", values.Map{"title": "haiku"})
	sonnet := mustCreate(t, recs, "model", values.Map{"title": "sonnet"})

	// (a) a turn given its own model keeps it over its session's.
	turn := mustCreate(t, recs, "turn", values.Map{"title": "t", "session": r.session.Ref(), "model": haiku.Ref()})
	wantSingular(t, turn, haiku)
	// Its child takes the turn's model (depth 1), not the session's (2).
	wantSingular(t, mustCreate(t, recs, "tool_call", values.Map{"parent": turn.Ref()}), haiku)
	// A child that sets its own model beats both.
	recs.SetHierarchy("tool_call", "turn", []string{"model"})
	wantSingular(t, mustCreate(t, recs, "tool_call", values.Map{"parent": turn.Ref(), "model": sonnet.Ref()}), sonnet)

	// (b) subtask -> sub-subtask: each inherits the project, and the task
	// kind is never inherited (only the parent edge links tasks).
	project := mustCreate(t, recs, "project", values.Map{"title": "P"})
	root := mustCreate(t, recs, "task", values.Map{"title": "root", "project": project.Ref()})
	sub := mustCreate(t, recs, "task", values.Map{"title": "sub", "parent": root.Ref()})
	subsub := mustCreate(t, recs, "task", values.Map{"title": "subsub", "parent": sub.Ref()})
	wantSingular(t, sub, project)
	wantSingular(t, subsub, project)
	if got := refTexts(subsub.Lineage()); !slices.Equal(got, refTexts([]values.Ref{sub.Ref(), project.Ref()})) {
		t.Errorf("sub-subtask lineage = %v, want its parent and the project", got)
	}
	wantRelated(t, project, "task", root, sub, subsub)
}

func TestCreateFromSources(t *testing.T) {
	recs := newGraphRecords(t)
	project := mustCreate(t, recs, "project", values.Map{"title": "P"})
	task := mustCreate(t, recs, "task", values.Map{"title": "T", "project": project.Ref()})
	lane1 := mustCreate(t, recs, "lane", values.Map{"title": "L1", "task": task.Ref()})
	lane2 := mustCreate(t, recs, "lane", values.Map{"title": "L2", "task": task.Ref()})

	// (c) a merge report made from two lanes of one task: the task and the
	// project are singular, the lanes stay many.
	report, err := recs.CreateFrom("merge_report", values.Map{"title": "merged"}, lane1, lane2)
	if err != nil {
		t.Fatalf("CreateFrom: %v", err)
	}
	wantSingular(t, report, task)
	wantSingular(t, report, project)
	if got, ok := report.Singular("lane"); ok {
		t.Errorf("merge_report.Singular(lane) = %s, want none (2 lanes)", got.Ref())
	}
	wantRelated(t, report, "lane", lane1, lane2)
	wantRelated(t, task, "merge_report", report)
	wantRelated(t, lane1, "merge_report", report)

	// Lanes of two tasks in two projects tie on both: neither is stamped.
	otherTask := mustCreate(t, recs, "task", values.Map{"title": "T2", "project": mustCreate(t, recs, "project", values.Map{"title": "P2"}).Ref()})
	lane3 := mustCreate(t, recs, "lane", values.Map{"title": "L3", "task": otherTask.Ref()})
	torn, err := recs.CreateFrom("merge_report", values.Map{"title": "torn"}, lane1, lane3)
	if err != nil {
		t.Fatalf("CreateFrom: %v", err)
	}
	wantRelated(t, torn, "task")
	wantRelated(t, torn, "project")
	wantRelated(t, torn, "lane", lane1, lane3)
}

func TestRegisteredKeyIsTheResultDB(t *testing.T) {
	open := func(name string) *data.Store {
		t.Helper()
		store, err := data.Open(filepath.Join(t.TempDir(), name+".db"))
		if err != nil {
			t.Fatalf("data.Open: %v", err)
		}
		t.Cleanup(func() { _ = store.Close() })
		return store
	}
	records.Register("", open("main"))
	archive := records.Register("archive", open("archive"))
	t.Cleanup(func() { records.Remove(records.DefaultKey); records.Remove("archive") })

	if _, err := records.Create("note", values.Map{"title": "n"}); err != nil {
		t.Fatalf("records.Create: %v", err)
	}
	res, err := records.Execute(values.QuerySpec{Kind: "note", Page: &values.Pagination{}})
	if err != nil || res.DB() != records.DefaultKey || res.Len() != 1 {
		t.Errorf("default Execute: db %q len %d err %v", res.DB(), res.Len(), err)
	}
	old, err := archive.Execute(values.QuerySpec{Kind: "note"})
	if err != nil || old.DB() != "archive" || archive.DB() != "archive" || !old.Empty() {
		t.Errorf("archive Execute: db %q len %d err %v", old.DB(), old.Len(), err)
	}
	if next, err := old.Requery(); err != nil || next.DB() != "archive" {
		t.Errorf("archive Requery: db %q err %v", next.DB(), err)
	}
	// The shorthand reaches the default instance's scope and hierarchy too.
	if err := records.SetHierarchy("review", "lane", nil); err != nil {
		t.Fatalf("records.SetHierarchy: %v", err)
	}
	if table, err := records.Hierarchy(); err != nil || table["review"].Parent != "lane" {
		t.Errorf("records.Hierarchy review = %+v, err %v", table["review"], err)
	}
	scoped, err := records.In(values.NewScope(records.DefaultKey).With("pane", mkRef("pane", "p1")))
	if got, ok := scoped.Scope().Ref("pane"); err != nil || !ok || got.ID != "p1" || scoped.DB() != records.DefaultKey {
		t.Errorf("records.In scope = %v %v, err %v", got, ok, err)
	}
}
