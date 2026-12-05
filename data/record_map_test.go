package data

import (
	"slices"
	"testing"

	"ofam.dev/ochazuke/core"
)

// mapFixture: question -about-> task <-track- lane -plan-> document,
// lane -claim-> pane, and a cycle lane -related-> other -related-> lane.
type mapFixture struct {
	s                                      *Store
	task, lane, doc, pane, question, other core.Ref
}

func newMapFixture(t *testing.T) mapFixture {
	t.Helper()
	s := openTest(t)
	f := mapFixture{s: s}
	f.task = create(t, s, KindTask, map[string]any{"title": "Ship maps"}).Ref()
	f.lane = create(t, s, KindLane, map[string]any{"title": "Map lane"}).Ref()
	f.doc = create(t, s, KindDocument, map[string]any{"title": "Spec"}).Ref()
	f.pane = create(t, s, KindPane, map[string]any{"title": "worker"}).Ref()
	f.question = create(t, s, KindQuestion, map[string]any{"title": "Which format?"}).Ref()
	f.other = create(t, s, KindLane, map[string]any{"title": "Other lane"}).Ref()
	relate(t, s, f.lane, "track", f.task)
	relate(t, s, f.lane, "plan", f.doc)
	relate(t, s, f.lane, "claim", f.pane)
	relate(t, s, f.question, "about", f.task)
	relate(t, s, f.lane, "related", f.other)
	relate(t, s, f.other, "related", f.lane)
	return f
}

func mapRefs(m RecordMap) []core.Ref {
	var out []core.Ref
	for _, n := range m.Nodes {
		out = append(out, n.Ref)
	}
	return out
}

func TestBuildRecordMapDepthsAndCycles(t *testing.T) {
	f := newMapFixture(t)
	one, err := f.s.BuildRecordMap(f.task, RecordMapOptions{Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got := mapRefs(one); len(got) != 3 || got[0] != f.task || !slices.Contains(got, f.lane) || !slices.Contains(got, f.question) {
		t.Fatalf("depth 1 nodes %v", got)
	}
	if one.Direction != MapDirBoth || one.Truncated {
		t.Fatalf("depth 1 map %+v", one)
	}

	two, err := f.s.BuildRecordMap(f.task, RecordMapOptions{Depth: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(two.Nodes) != 6 {
		t.Fatalf("depth 2 nodes %v", mapRefs(two))
	}
	if n, _ := two.Node(f.doc); n.Depth != 2 || n.Title != "Spec" {
		t.Fatalf("doc node %+v", n)
	}
	// Both halves of the cycle are edges once each; no node repeats.
	if len(two.Edges) != 6 {
		t.Fatalf("depth 2 edges %+v", two.Edges)
	}
	three, err := f.s.BuildRecordMap(f.task, RecordMapOptions{Depth: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(three.Nodes) != 6 || len(three.Edges) != 6 {
		t.Fatalf("depth 3 grew past the graph: %d nodes %d edges", len(three.Nodes), len(three.Edges))
	}
	// Deterministic order: depth, then kind, then title.
	for i := 1; i < len(two.Nodes); i++ {
		a, b := two.Nodes[i-1], two.Nodes[i]
		if a.Depth > b.Depth || (a.Depth == b.Depth && a.Ref.Kind > b.Ref.Kind) {
			t.Fatalf("nodes out of order: %+v before %+v", a, b)
		}
	}
}

func TestBuildRecordMapDirectionsAndTruncation(t *testing.T) {
	f := newMapFixture(t)
	out, err := f.s.BuildRecordMap(f.lane, RecordMapOptions{Depth: 1, Direction: MapDirOut})
	if err != nil {
		t.Fatal(err)
	}
	if got := mapRefs(out); len(got) != 5 || slices.Contains(got, f.question) {
		t.Fatalf("out nodes %v", got)
	}
	in, err := f.s.BuildRecordMap(f.task, RecordMapOptions{Depth: 2, Direction: MapDirIn})
	if err != nil {
		t.Fatal(err)
	}
	if got := mapRefs(in); len(got) != 4 || slices.Contains(got, f.doc) || !slices.Contains(got, f.other) {
		t.Fatalf("in nodes %v", got)
	}
	for _, e := range in.Edges {
		if e.Direction != MapDirIn {
			t.Fatalf("in edge %+v", e)
		}
	}
	cut, err := f.s.BuildRecordMap(f.task, RecordMapOptions{Depth: 3, MaxNodes: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(cut.Nodes) != 3 || !cut.Truncated {
		t.Fatalf("truncated map %d nodes truncated=%v", len(cut.Nodes), cut.Truncated)
	}
	if _, err := f.s.BuildRecordMap(f.task, RecordMapOptions{Direction: "sideways"}); err == nil {
		t.Fatal("unknown direction accepted")
	}
	if _, err := f.s.BuildRecordMap(core.Ref{Kind: KindTask, ID: "missing"}, RecordMapOptions{}); err == nil {
		t.Fatal("missing root accepted")
	}
}

func TestBuildRecordMapArchived(t *testing.T) {
	f := newMapFixture(t)
	if _, _, err := f.s.Patch(PatchInput{Ref: f.doc, Fields: map[string]any{ColArchiveStatus: ArchiveArchived}}, owner); err != nil {
		t.Fatal(err)
	}
	m, err := f.s.BuildRecordMap(f.lane, RecordMapOptions{Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(mapRefs(m), f.doc) {
		t.Fatal("archived record mapped by default")
	}
	m, err = f.s.BuildRecordMap(f.lane, RecordMapOptions{Depth: 1, IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := m.Node(f.doc); !ok || !n.Archived {
		t.Fatalf("archived node %+v %v", n, ok)
	}
}

func TestBuildRecordMapFollowsRefFieldsAndRelations(t *testing.T) {
	s := openTest(t)
	task := create(t, s, KindTask, map[string]any{"title": "History tracking"})
	pane := create(t, s, KindPane, map[string]any{"title": "Retooling", "task": task.Ref()})
	turn := create(t, s, KindTurn, map[string]any{"title": "Build turn tracking", "pane": pane.Ref(), "task": task.Ref(), "turnStatus": "running"})
	doc := create(t, s, KindDocument, map[string]any{"title": "Design report", "task": task.Ref()})
	if err := LinkToTurn(s, doc.Ref(), turn.ID, owner); err != nil {
		t.Fatal(err)
	}
	svc := create(t, s, KindService, map[string]any{"name": "docs dev", "turn": turn.Ref(), "pane": pane.Ref(), "serviceStatus": "running"})

	// Starting from task: depth 2 reaches turn (via ref field), doc (via task ref & spawnedBy), pane, and service (via turn ref).
	m, err := s.BuildRecordMap(task.Ref(), RecordMapOptions{Depth: 2})
	if err != nil {
		t.Fatal(err)
	}
	refs := mapRefs(m)
	for _, want := range []core.Ref{task.Ref(), pane.Ref(), turn.Ref(), doc.Ref(), svc.Ref()} {
		if !slices.Contains(refs, want) {
			t.Fatalf("task map missing %s; got %v", want, refs)
		}
	}
	// Starting from doc: depth 2 reaches turn (spawnedBy) and service (incoming ref on turn).
	fromDoc, err := s.BuildRecordMap(doc.Ref(), RecordMapOptions{Depth: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fromDoc.Node(turn.Ref()); !ok {
		t.Fatalf("doc map missing originating turn %s: %+v", turn.Ref(), fromDoc.Nodes)
	}
	if _, ok := fromDoc.Node(svc.Ref()); !ok {
		t.Fatalf("doc map missing sibling service %s via turn: %+v", svc.Ref(), fromDoc.Nodes)
	}
}
