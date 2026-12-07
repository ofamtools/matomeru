package queue_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/config"
	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/queue"
	"ofam.dev/matomeru/subsystems/records"
	"ofam.dev/matomeru/subsystems/values"
)

func openQueue(t *testing.T) (*queue.Queue, *subsystems.Prototype, *events.Events) {
	t.Helper()
	cfg, err := config.New("")
	must(t, err)
	noun, err := cfg.Load(values.Ref{Kind: "noun", ID: "queue"})
	must(t, err)
	raw, err := json.Marshal(noun.Raw())
	must(t, err)
	var schema data.Schema
	must(t, json.Unmarshal(raw, &schema))
	if problems := data.ValidateSchema(schema); len(problems) > 0 {
		t.Fatalf("invalid bundled queue schema: %v", problems)
	}
	store, err := records.OpenStore(filepath.Join(t.TempDir(), "queue.db"))
	must(t, err)
	t.Cleanup(func() { _ = store.Close() })
	store.Registry().Register(data.NormalizeSchema(schema))
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg)
	r := proto.Records()
	bus := events.New()
	return queue.New(r.Reader(), r.Writer(), r.Creator(), bus), proto, bus
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestQueueLifecycle(t *testing.T) {
	service, proto, bus := openQueue(t)
	r := proto.Records()
	project, err := r.Create("task", values.Map{"title": "Release project"})
	must(t, err)
	task, err := r.Create("task", values.Map{"title": "Release task"})
	must(t, err)
	lane, err := r.Create("lane", values.Map{"title": "Release lane"})
	must(t, err)
	q, err := service.Create(queue.QueueSpec{
		Title: "Release", ProjectRef: project.Ref(), LaneRef: lane.Ref(),
		Harness: "codex", Model: "model", PromptTemplate: "Implement {{prompt}}", MaxConcurrent: 1,
	})
	must(t, err)
	if q.Title() != "Release" || q.ProjectRef() != project.Ref() || q.LaneRef() != lane.Ref() ||
		q.Harness() != "codex" || q.Model() != "model" || q.PromptTemplate() != "Implement {{prompt}}" ||
		q.MaxConcurrent() != 1 || q.IsPaused() {
		t.Fatalf("created queue properties = %v", q.Record().Raw())
	}
	if related := q.Record().Related("project"); related.Len() != 1 {
		t.Fatalf("queue project relation count = %d", related.Len())
	}

	edited, err := q.EditAgent("claude", "Review {{prompt}}")
	must(t, err)
	if edited.Harness() != "claude" || edited.PromptTemplate() != "Review {{prompt}}" || edited.Model() != "model" {
		t.Fatalf("edited queue properties = %v", edited.Record().Raw())
	}
	first, err := service.Enqueue(q.Ref(), queue.ItemSpec{Title: "Build", TaskRef: task.Ref(), LaneRef: lane.Ref(), Priority: 12, Order: 5})
	must(t, err)
	second, err := service.Enqueue(q.Ref(), queue.ItemSpec{Title: "Publish", Priority: 12, Order: 4})
	must(t, err)
	third, err := service.Enqueue(q.Ref(), queue.ItemSpec{Title: "Cleanup", Priority: 2, Order: 0})
	must(t, err)
	if first.QueueRef() != q.Ref() || first.TaskRef() != task.Ref() || first.LaneRef() != lane.Ref() {
		t.Fatalf("item links = %v", first.Record().Raw())
	}
	if related := first.Record().Related("task"); related.Len() != 1 {
		t.Fatalf("item task relation count = %d", related.Len())
	}
	other, err := service.Create(queue.QueueSpec{Title: "Other queue"})
	must(t, err)
	foreign, err := service.Enqueue(other.Ref(), queue.ItemSpec{Title: "Foreign", Priority: 999})
	must(t, err)
	if _, err := q.Reorder(foreign.Ref(), 0); err == nil {
		t.Fatal("queue accepted a reorder of another queue's item")
	}
	if _, err := q.Complete(foreign.Ref()); err == nil {
		t.Fatal("queue accepted completion of another queue's item")
	}
	if _, err := q.Complete(third.Ref()); err == nil {
		t.Fatal("queue completed pending work")
	}
	if reordered, err := q.Reorder(first.Ref(), 3); err != nil || reordered.Order() != 3 {
		t.Fatalf("reorder = %d, %v", reordered.Order(), err)
	}
	fresh, err := service.Open(q.Ref())
	must(t, err)
	if fresh.Harness() != "claude" || fresh.PromptTemplate() != "Review {{prompt}}" {
		t.Fatalf("reopened queue properties = %v", fresh.Record().Raw())
	}
	assertItems(t, queue.Pending(fresh), first, second, third)
	assertItems(t, queue.Filter(fresh, "pUbLiSh"), second)
	assertItems(t, queue.SortBy(fresh, "priority", false), third, first, second)
	assertItems(t, queue.Pending(fresh), first, second, third)
	detached := fresh.Items()
	detached[0] = foreign
	assertItems(t, fresh.Items(), first, second, third)

	bus.Subscribe("queue.dispatched", func(event events.Event) {
		opened, openErr := service.Open(event.Subject)
		must(t, openErr)
		running := queue.Running(opened)
		if len(running) != 1 || running[0].Ref() != event.Payload["item"] {
			t.Errorf("dispatch subscriber saw running = %v, event = %v", itemRefs(running), event)
		}
	})
	paused, err := q.Pause()
	must(t, err)
	if !paused.IsPaused() {
		t.Fatal("pause did not update the returned snapshot")
	}
	if _, err := q.Pause(); err != nil {
		t.Fatal(err)
	}
	assertBlocked(t, q)
	resumed, err := paused.Resume()
	must(t, err)
	if resumed.IsPaused() {
		t.Fatal("resume left queue paused")
	}
	assertClaim(t, paused, first)
	assertBlocked(t, q)

	completed, err := q.Complete(first.Ref())
	must(t, err)
	if !completed.IsCompleted() {
		t.Fatalf("completed item state = %q", completed.Status())
	}
	_, err = q.Complete(first.Ref())
	must(t, err)
	assertClaim(t, q, second)
	failed, err := q.Fail(second.Ref(), "agent exited")
	must(t, err)
	if !failed.IsFailed() || failed.Reason() != "agent exited" {
		t.Fatalf("failed item properties = %v", failed.Record().Raw())
	}
	assertClaim(t, q, third)
	fresh, err = service.Open(q.Ref())
	must(t, err)
	if pending := queue.Pending(fresh); len(pending) != 0 {
		t.Fatalf("pending items after claim = %v", itemRefs(pending))
	}
	assertItems(t, queue.Running(fresh), third)
	var topics []string
	for _, event := range bus.History() {
		if event.Subject == q.Ref() {
			topics = append(topics, event.Topic)
		}
	}
	want := []string{
		"queue.enqueued", "queue.enqueued", "queue.enqueued", "queue.paused", "queue.resumed",
		"queue.dispatched", "queue.completed", "queue.dispatched", "queue.failed", "queue.dispatched",
	}
	if !slices.Equal(topics, want) {
		t.Fatalf("queue event topics = %v, want %v", topics, want)
	}

	page, err := proto.UI().Open(values.Route{View: "queue"})
	must(t, err)
	regions := page.Regions()
	if len(regions) != 2 || regions[1].Follows() != regions[0].ID() || regions[0].Nav().Items().Len() != 6 {
		t.Fatalf("queue page regions = %v", regions)
	}
	if warnings := proto.UI().Project(proto.UI().Mount(page)).Warnings(); len(warnings) != 0 {
		t.Fatalf("queue page warnings = %v", warnings)
	}
}

func TestConcurrentClaimUsesLiveCapacity(t *testing.T) {
	service, _, _ := openQueue(t)
	q, err := service.Create(queue.QueueSpec{Title: "One at a time", MaxConcurrent: 1})
	must(t, err)
	for n := range 3 {
		_, err := service.Enqueue(q.Ref(), queue.ItemSpec{Title: fmt.Sprintf("Work %d", n), Order: n})
		must(t, err)
	}

	// Every worker holds the same pre-enqueue snapshot and starts together.
	start := make(chan struct{})
	results := make(chan queue.Item, 12)
	var wg sync.WaitGroup
	for range cap(results) {
		wg.Go(func() {
			<-start
			item, ok, err := q.ClaimNext()
			if err != nil {
				t.Errorf("claim failed: %v", err)
				return
			}
			if ok {
				results <- item
			}
		})
	}
	close(start)
	wg.Wait()
	close(results)
	if len(results) != 1 {
		t.Fatalf("successful claims = %d, want one", len(results))
	}
	claimed := <-results
	opened, err := service.Open(q.Ref())
	must(t, err)
	assertItems(t, queue.Running(opened), claimed)
	if claimed.Order() != 0 || len(queue.Pending(opened)) != 2 {
		t.Fatalf("claimed order = %d, pending = %v", claimed.Order(), itemRefs(queue.Pending(opened)))
	}
}

func TestQueueWorksWithLegacyRecordSchema(t *testing.T) {
	store, err := records.OpenStore(filepath.Join(t.TempDir(), "legacy.db"))
	must(t, err)
	t.Cleanup(func() { _ = store.Close() })
	r := records.New(store)
	service := queue.New(r.Reader(), r.Writer(), r.Creator(), nil)
	queue.Register(queue.DefaultKey, service)
	t.Cleanup(func() { queue.Remove(queue.DefaultKey) })
	q, err := queue.Create(queue.QueueSpec{Title: "Legacy queue", Harness: "codex", PromptTemplate: "Review"})
	must(t, err)
	item, err := queue.Enqueue(q.Ref(), queue.ItemSpec{Title: "Work", Priority: 10000000, Order: 20000000})
	must(t, err)
	if item.Priority() != 10000000 || item.Order() != 20000000 {
		t.Fatalf("stored dispatch rank = %d/%d", item.Priority(), item.Order())
	}
	fresh, err := queue.Open(q.Ref())
	must(t, err)
	if fresh.Harness() != "codex" || fresh.PromptTemplate() != "Review" {
		t.Fatalf("legacy queue properties = %v", fresh.Record().Raw())
	}
	assertItems(t, queue.Pending(fresh), item)
	assertClaim(t, fresh, item)
}

func assertBlocked(t *testing.T, q queue.WorkQueue) {
	t.Helper()
	item, ok, err := q.ClaimNext()
	must(t, err)
	if ok {
		t.Fatalf("unexpectedly claimed %s", item.Ref())
	}
}

func assertClaim(t *testing.T, q queue.WorkQueue, want queue.Item) {
	t.Helper()
	item, ok, err := q.ClaimNext()
	must(t, err)
	if !ok || item.Ref() != want.Ref() || !item.IsRunning() {
		t.Fatalf("claimed %s (%q), want running %s", item.Ref(), item.Status(), want.Ref())
	}
}

func assertItems(t *testing.T, got []queue.Item, want ...queue.Item) {
	t.Helper()
	if !slices.Equal(itemRefs(got), itemRefs(want)) {
		t.Fatalf("items = %v, want %v", itemRefs(got), itemRefs(want))
	}
}

func itemRefs(items []queue.Item) []values.Ref {
	out := make([]values.Ref, 0, len(items))
	for _, item := range items {
		out = append(out, item.Ref())
	}
	return out
}
