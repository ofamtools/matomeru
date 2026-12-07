package refiner_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/refiner"
	"ofam.dev/matomeru/subsystems/values"
)

type fixture struct {
	subsystem *refiner.Refiner
	store     *data.Store
	proto     *subsystems.Prototype
	bus       *events.Events
	failBatch bool
}

func setup(t *testing.T) *fixture {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "refiner.db"))
	check(t, err)
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New("")
	check(t, err)
	noun, err := cfg.Load(values.Ref{Kind: "noun", ID: refiner.Kind})
	check(t, err)
	raw, err := json.Marshal(noun.Raw())
	check(t, err)
	schema, err := data.DecodeSchema(raw)
	check(t, err)
	store.Registry().Register(data.NormalizeSchema(schema))
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	f := &fixture{store: store, proto: proto, bus: events.New()}
	f.subsystem = f.makeRefiner(nil)
	return f
}

func (f *fixture) makeRefiner(spawner refiner.Spawner) *refiner.Refiner {
	records := f.proto.Records()
	writer := refiner.WithAtomicPatches(records.Writer(), f.atomicPatches)
	return refiner.New(records.Reader(), writer, records.Creator(), f.proto.Messaging(), f.bus, spawner)
}

func (f *fixture) atomicPatches(action string, patches []refiner.Patch) error {
	inputs := make([]data.PatchInput, 0, len(patches))
	for _, patch := range patches {
		ref, _ := data.AsRef(map[string]any{"kind": patch.Ref.Kind, "id": patch.Ref.ID})
		inputs = append(inputs, data.PatchInput{Ref: ref, Fields: patch.Fields})
	}
	if f.failBatch {
		missing, _ := data.AsRef(map[string]any{"kind": "task", "id": "missing"})
		inputs = append(inputs, data.PatchInput{Ref: missing, Fields: values.Map{"title": "force a rollback"}})
	}
	_, err := f.store.PatchMany(inputs, action, "", records.DefaultActor)
	return err
}

func (f *fixture) task(t *testing.T, title string, order int, parent values.Ref) values.Ref {
	t.Helper()
	fields := values.Map{"title": title, "order": order}
	if !parent.IsZero() {
		fields["parent"] = parent
	}
	rec, err := f.proto.Records().Create("task", fields)
	check(t, err)
	return rec.Ref()
}

func (f *fixture) load(t *testing.T, ref values.Ref) values.Record {
	t.Helper()
	rec, err := f.proto.Records().Load(ref)
	check(t, err)
	return rec
}

func (f *fixture) records(t *testing.T, refs []values.Ref) values.RecordSet {
	t.Helper()
	var out []values.Record
	for _, ref := range refs {
		out = append(out, f.load(t, ref))
	}
	return values.NewRecordSet(out, f.proto.Records().Reader())
}

func (f *fixture) prepare(t *testing.T, roots ...values.Ref) refiner.Proposal {
	t.Helper()
	proposal, err := f.subsystem.Dispatch(refiner.RefineSpec{Roots: roots, TargetPane: "worker"})
	check(t, err)
	rewritten := make([]refiner.RewrittenNode, 0, len(proposal.Originals()))
	for _, original := range proposal.Originals() {
		rewritten = append(rewritten, refiner.RewrittenNode{Originals: []values.Ref{original}, Fields: values.Map{"title": "Rewrite " + f.load(t, original).Title()}})
	}
	proposal, err = f.subsystem.RecordRewrite(proposal.Ref(), rewritten)
	check(t, err)
	return proposal
}

func TestSQLiteRefinementLifecycle(t *testing.T) {
	f := setup(t)
	outer := f.task(t, "Outer parent", 0, values.Ref{})
	focused := f.task(t, "Focused", 3, outer)
	laterChild := f.task(t, "Later child", 25, focused)
	child := f.task(t, "Child", 4, focused)
	grandchild := f.task(t, "Grandchild", 5, child)
	marked := f.task(t, "Marked sibling", 12, outer)
	markedChild := f.task(t, "Marked child", 6, marked)
	_, err := f.proto.Records().Writer().Patch(marked, values.Map{"markStatus": "marked"})
	check(t, err)
	roots := []values.Ref{grandchild, focused, marked, child, marked}
	want := []values.Ref{focused, child, grandchild, laterChild, marked, markedChild}
	selected, err := f.subsystem.CollectSubtree(roots...)
	check(t, err)
	checkRefs(t, selected.Records(), want)
	if selected.Nodes()[0].Parent() != outer || selected.Nodes()[2].Parent() != child {
		t.Fatal("selection did not keep actual parent references")
	}

	proposal, err := f.subsystem.Dispatch(refiner.RefineSpec{
		Roots: roots, Prompt: "Preserve the hierarchy and tighten the titles.", FromPane: "author", TargetPane: "worker",
	})
	check(t, err)
	checkStatus(t, proposal, refiner.StatusDispatched)
	doc := f.load(t, proposal.Snapshot())
	if doc.Kind() != "document" || !strings.Contains(doc.Field("body").DisplayText(), "Preserve the hierarchy") {
		t.Fatalf("snapshot body = %q", doc.Field("body").DisplayText())
	}
	documents, err := f.proto.Records().Reader().Related(proposal.Ref(), "snapshot")
	check(t, err)
	if len(documents) != 1 || documents[0].Ref() != doc.Ref() {
		t.Fatalf("related snapshot = %v", documents)
	}
	inbox, err := f.proto.Messaging().Inbox("worker", true)
	check(t, err)
	message, ok := inbox.First()
	if !ok || !strings.Contains(message.Field("body").DisplayText(), proposal.Ref().String()) ||
		!strings.Contains(message.Field("body").DisplayText(), grandchild.ID) {
		t.Fatalf("message omitted proposal or descendants: %q", message.Field("body").DisplayText())
	}

	var rewritten []refiner.RewrittenNode
	// The agent can return children before their replacement parent.
	for _, ref := range slices.Backward(want) {
		rewritten = append(rewritten, refiner.RewrittenNode{
			Originals: []values.Ref{ref}, Fields: values.Map{"title": "Refined " + f.load(t, ref).Title()},
		})
	}
	proposal, err = f.subsystem.RecordRewrite(proposal.Ref(), rewritten)
	check(t, err)
	checkStatus(t, proposal, refiner.StatusPendingReview)
	drafts := proposal.Rewrites()
	for i, rewrite := range drafts {
		for _, relation := range []string{"refines", "replaces"} {
			linked, err := f.proto.Records().Reader().Related(rewrite, relation)
			check(t, err)
			if len(linked) != 1 || linked[0].Ref() != rewritten[i].Originals[0] {
				t.Fatalf("%s %s -> %v", rewrite, relation, linked)
			}
		}
	}
	all := append(slices.Clone(want), drafts...)
	checkRefs(t, refiner.Visible(f.records(t, all)), want)

	f.failBatch = true
	if _, err := f.subsystem.Approve(proposal.Ref()); !errors.Is(err, data.ErrNotFound) {
		t.Fatalf("partially written approval: %v", err)
	}
	f.failBatch = false
	checkRefs(t, refiner.Visible(f.records(t, all)), want)
	if got := f.load(t, proposal.Ref()).Field("refinementStatus").DisplayText(); got != refiner.StatusPendingReview {
		t.Fatalf("status after rolled back approval = %s", got)
	}

	proposal, err = f.subsystem.Approve(proposal.Ref())
	check(t, err)
	checkStatus(t, proposal, refiner.StatusApproved)
	bySource := map[values.Ref]values.Ref{}
	for i, ref := range drafts {
		source := rewritten[i].Originals[0]
		bySource[source] = ref
		current := f.load(t, source)
		replacement, _ := current.Field("supersededBy").AsRef()
		if replacement != ref || current.Field("archiveStatus").DisplayText() != "archived" {
			t.Fatalf("original %s was not archived and linked", source)
		}
	}
	for _, checkSlot := range []struct{ source, parent values.Ref }{
		{focused, outer}, {child, bySource[focused]}, {grandchild, bySource[child]}, {marked, outer},
	} {
		record := f.load(t, bySource[checkSlot.source])
		parent, _ := record.Field("parent").AsRef()
		if parent != checkSlot.parent || record.Field("order").DisplayText() != f.load(t, checkSlot.source).Field("order").DisplayText() {
			t.Fatalf("replacement %s slot = %s, %s", record.Ref(), parent, record.Field("order").DisplayText())
		}
	}
	set := f.records(t, all)
	checkRefs(t, refiner.Visible(set), drafts)
	checkRefs(t, refiner.WithOriginals(set), all)
	checkRefs(t, refiner.OnlyOriginals(set), want)
	history := f.bus.History()
	if len(history) != 2 || history[0].Topic != "refiner.dispatched" || history[1].Topic != "refiner.approved" {
		t.Fatalf("lifecycle events = %v", history)
	}
	next, err := f.subsystem.Dispatch(refiner.RefineSpec{Roots: []values.Ref{outer}, TargetPane: "worker"})
	check(t, err)
	if slices.Contains(next.Originals(), focused) || !slices.Contains(next.Originals(), bySource[focused]) {
		t.Fatalf("repeat dispatch selected superseded subtree: %v", next.Originals())
	}

	proposal, err = f.subsystem.RestoreOriginals(proposal.Ref())
	check(t, err)
	checkStatus(t, proposal, refiner.StatusRestored)
	checkRefs(t, refiner.Visible(f.records(t, all)), want)
	checkRefs(t, refiner.OnlyOriginals(f.records(t, all)), nil)

	rejected := f.prepare(t, focused)
	rejectedDrafts := rejected.Rewrites()
	_, err = f.proto.Records().Writer().Restore(rejectedDrafts[0])
	check(t, err)
	rejected, err = f.subsystem.Reject(rejected.Ref(), "Different direction")
	check(t, err)
	checkStatus(t, rejected, refiner.StatusRejected)
	if rejected.Record().Field("rejectionReason").DisplayText() != "Different direction" ||
		rejected.Record().Field("archiveStatus").DisplayText() != "archived" {
		t.Fatal("rejected proposal was not archived with its reason")
	}
	checkRefs(t, refiner.Visible(f.records(t, append(want, rejectedDrafts...))), want)
}

func TestSQLiteEdgeOnlyAndCycle(t *testing.T) {
	f := setup(t)
	ancestor := f.task(t, "Ancestor", 0, values.Ref{})
	root := f.task(t, "Root", 0, values.Ref{})
	child := f.task(t, "Child", 0, values.Ref{})
	writer := f.proto.Records().Writer()
	_, err := writer.Relate(values.EdgeParent, root, ancestor)
	check(t, err)
	_, err = writer.Relate(values.EdgeParent, child, root)
	check(t, err)
	got, err := f.subsystem.CollectSubtree(root)
	check(t, err)
	checkRefs(t, got.Records(), []values.Ref{root, child})
	if got.Nodes()[0].Parent() != ancestor || got.Nodes()[1].Parent() != root {
		t.Fatal("edge-only parents were not retained")
	}
	_, err = writer.Relate(values.EdgeParent, ancestor, child)
	check(t, err)
	got, err = f.subsystem.CollectSubtree(root, child)
	check(t, err)
	checkRefs(t, got.Records(), []values.Ref{root, child, ancestor})

	records := f.proto.Records()
	records.SetHierarchy("note", "task", nil)
	note, err := records.Create("note", values.Map{"title": "Property-only child"})
	check(t, err)
	_, err = writer.Patch(note.Ref(), values.Map{"task": root})
	check(t, err)
	got, err = f.subsystem.CollectSubtree(root)
	check(t, err)
	checkRefs(t, got.Records(), []values.Ref{root, child, ancestor, note.Ref()})
	if got.Nodes()[3].Parent() != root || got.Nodes()[3].ParentField() != "task" {
		t.Fatal("declared cross-kind parent property was not retained")
	}
}

func TestConcurrentApprovalChoosesOneProposal(t *testing.T) {
	f := setup(t)
	root := f.task(t, "Shared original", 0, values.Ref{})
	a, b := f.prepare(t, root), f.prepare(t, root)
	second := f.makeRefiner(nil)
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for r, p := range map[*refiner.Refiner]refiner.Proposal{f.subsystem: a, second: b} {
		workers.Go(func() {
			_, err := r.Approve(p.Ref())
			results <- err
		})
	}
	workers.Wait()
	close(results)
	var approvals int
	for err := range results {
		if err == nil {
			approvals++
		}
	}
	if approvals != 1 {
		t.Fatalf("successful concurrent approvals = %d", approvals)
	}
	set := f.records(t, append(a.Rewrites(), b.Rewrites()...))
	if refiner.Visible(set).Len() != 1 {
		t.Fatal("multiple active replacements after competing approvals")
	}
}

type failLinkWriter struct {
	values.RecordWriter
	failNextReplace bool
}

func (w *failLinkWriter) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	if kind == "replaces" && w.failNextReplace {
		w.failNextReplace = false
		return values.SaveResult{}, errors.New("interrupted write")
	}
	return w.RecordWriter.Relate(kind, from, to)
}

func TestRetryReusesStagedDraft(t *testing.T) {
	f := setup(t)
	root := f.task(t, "Original", 0, values.Ref{})
	records := f.proto.Records()
	writer := &failLinkWriter{RecordWriter: records.Writer(), failNextReplace: true}
	r := refiner.New(records.Reader(), writer, records.Creator(), f.proto.Messaging(), f.bus, nil)
	proposal, err := r.Dispatch(refiner.RefineSpec{Roots: []values.Ref{root}, TargetPane: "worker"})
	check(t, err)
	result := []refiner.RewrittenNode{{Originals: []values.Ref{root}, Fields: values.Map{"title": "Retry draft"}}}
	if _, err := r.RecordRewrite(proposal.Ref(), result); err == nil {
		t.Fatal("interrupted lineage write succeeded")
	}
	staged, err := records.Reader().Related(proposal.Ref(), "stagedRewrite")
	check(t, err)
	if len(staged) != 1 || staged[0].Field("archiveStatus").DisplayText() != "archived" {
		t.Fatalf("first attempt's staged drafts = %v", staged)
	}
	proposal, err = r.RecordRewrite(proposal.Ref(), result)
	check(t, err)
	checkStatus(t, proposal, refiner.StatusPendingReview)
	if !slices.Equal(proposal.Rewrites(), []values.Ref{staged[0].Ref()}) {
		t.Fatalf("retry did not preserve the staged identity: %v", proposal.Rewrites())
	}
	linked, err := records.Reader().Related(staged[0].Ref(), "replaces")
	check(t, err)
	if len(linked) != 1 || linked[0].Ref() != root {
		t.Fatalf("retry did not finish lineage: %v", linked)
	}
}

type spawnFunc func(string, string) error

func (fn spawnFunc) Spawn(agent, prompt string) error { return fn(agent, prompt) }

func TestSpawnFailureKeepsSnapshot(t *testing.T) {
	f := setup(t)
	root := f.task(t, "Original", 0, values.Ref{})
	deliveryErr := errors.New("spawn failed")
	r := f.makeRefiner(spawnFunc(func(agent, prompt string) error {
		if agent != "editor" || !strings.Contains(prompt, root.ID) {
			t.Fatal("spawn did not receive requested agent and source")
		}
		return deliveryErr
	}))
	proposal, err := r.Dispatch(refiner.RefineSpec{Roots: []values.Ref{root}, Agent: "editor"})
	if !errors.Is(err, deliveryErr) {
		t.Fatalf("dispatch error = %v", err)
	}
	checkStatus(t, proposal, refiner.StatusDispatchFailed)
	if proposal.Snapshot().IsZero() || len(f.bus.History()) != 0 {
		t.Fatal("failed dispatch did not retain its snapshot or published a success")
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func checkStatus(t *testing.T, proposal refiner.Proposal, want string) {
	t.Helper()
	if got := proposal.Status(); got != want {
		t.Fatalf("proposal status = %s, want %s", got, want)
	}
}

func checkRefs(t *testing.T, set values.RecordSet, want []values.Ref) {
	t.Helper()
	var got []values.Ref
	for _, record := range set.Items() {
		got = append(got, record.Ref())
	}
	if !slices.Equal(got, want) {
		t.Fatalf("record refs = %v, want %v", got, want)
	}
}
