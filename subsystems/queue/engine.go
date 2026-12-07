package queue

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/values"
)

const (
	kind = "queue"

	topicEnqueued   = "queue.enqueued"
	topicDispatched = "queue.dispatched"
	topicCompleted  = "queue.completed"
	topicFailed     = "queue.failed"
	topicPaused     = "queue.paused"
	topicResumed    = "queue.resumed"
)

// The engine serializes live reads with mutations, so callers holding
// different snapshots of this instance cannot claim the same work twice.
type engine struct {
	mu      sync.RWMutex
	reader  values.GraphReader
	writer  values.RecordWriter
	creator values.RecordCreator
	bus     *events.Events
}

func newEngine(reader values.GraphReader, writer values.RecordWriter, creator values.RecordCreator, bus *events.Events) *engine {
	return &engine{reader: reader, writer: writer, creator: creator, bus: bus}
}

func (e *engine) create(spec QueueSpec) (WorkQueue, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rec, err := e.creator.Create(kind, spec.fields())
	if err != nil {
		return WorkQueue{}, err
	}
	return newWorkQueue(rec, nil, e), nil
}

func (e *engine) open(ref values.Ref) (WorkQueue, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.load(ref)
}

func (e *engine) loadRecord(ref values.Ref) (values.Record, error) {
	if ref.Kind != kind || ref.ID == "" {
		return values.Record{}, fmt.Errorf("queue: expected queue reference, got %q", ref)
	}
	return e.reader.Load(ref)
}

func (e *engine) load(ref values.Ref) (WorkQueue, error) {
	rec, err := e.loadRecord(ref)
	if err != nil {
		return WorkQueue{}, err
	}
	set, err := e.reader.Query(values.QuerySpec{Kind: kind, Where: values.Map{"parent": ref}})
	if err != nil {
		return WorkQueue{}, err
	}
	items := itemsFromRecords(set.Items())
	slices.SortFunc(items, compareDispatch)
	return newWorkQueue(rec, items, e), nil
}

func (e *engine) enqueue(ref values.Ref, spec ItemSpec) (Item, error) {
	var event events.Event
	defer e.beginMutation(&event)()
	if _, err := e.loadRecord(ref); err != nil {
		return Item{}, err
	}
	rec, err := e.creator.Create(kind, spec.fields(ref))
	if err != nil {
		return Item{}, err
	}
	item := newItem(rec)
	event = itemEvent(topicEnqueued, ref, item)
	return item, nil
}

func (e *engine) setPaused(ref values.Ref, paused bool) (WorkQueue, error) {
	var event events.Event
	defer e.beginMutation(&event)()
	current, err := e.load(ref)
	if err != nil || current.IsPaused() == paused {
		return current, err
	}
	saved, err := e.writer.Patch(ref, values.Map{"paused": paused})
	if err != nil {
		return WorkQueue{}, err
	}
	topic := topicResumed
	if paused {
		topic = topicPaused
	}
	event = events.Event{Topic: topic, Subject: ref, Payload: values.Map{"paused": paused}}
	return current.withRecord(saved.Record()), nil
}

func (e *engine) editAgent(ref values.Ref, harness, prompt string) (WorkQueue, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	current, err := e.load(ref)
	if err != nil {
		return WorkQueue{}, err
	}
	saved, err := e.writer.Patch(ref, values.Map{"defaultHarness": harness, "promptOverride": prompt})
	if err != nil {
		return WorkQueue{}, err
	}
	return current.withRecord(saved.Record()), nil
}

func (e *engine) loadItem(queueRef, itemRef values.Ref) (Item, error) {
	rec, err := e.loadRecord(itemRef)
	if err != nil {
		return Item{}, err
	}
	item := newItem(rec)
	if item.QueueRef() != queueRef {
		return Item{}, fmt.Errorf("queue: item %s does not belong to %s", itemRef, queueRef)
	}
	return item, nil
}

func (e *engine) patchItem(ref values.Ref, fields values.Map) (Item, error) {
	result, err := e.writer.Patch(ref, fields)
	if err != nil {
		return Item{}, err
	}
	return newItem(result.Record()), nil
}

func (e *engine) reorder(queueRef, itemRef values.Ref, order int) (Item, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	item, err := e.loadItem(queueRef, itemRef)
	if err != nil || item.Order() == order {
		return item, err
	}
	return e.patchItem(itemRef, values.Map{"order": order})
}

func (e *engine) claimNext(ref values.Ref) (Item, bool, error) {
	var event events.Event
	defer e.beginMutation(&event)()
	current, err := e.load(ref)
	if err != nil || current.IsPaused() {
		return Item{}, false, err
	}
	view := current.View()
	if cap := current.MaxConcurrent(); cap > 0 && len(view.Running()) >= cap {
		return Item{}, false, nil
	}
	pending := view.Pending()
	if len(pending) == 0 {
		return Item{}, false, nil
	}
	item, err := e.patchItem(pending[0].Ref(), values.Map{"status": statusRunning})
	if err != nil {
		return Item{}, false, err
	}
	event = itemEvent(topicDispatched, ref, item)
	return item, true, nil
}

func (e *engine) finish(queueRef, itemRef values.Ref, status, reason string) (Item, error) {
	var event events.Event
	defer e.beginMutation(&event)()
	item, err := e.loadItem(queueRef, itemRef)
	if err != nil || item.Status() == status {
		return item, err
	}
	if !item.IsRunning() {
		return Item{}, fmt.Errorf("queue: item %s is %q, expected running", itemRef, item.Status())
	}
	saved, err := e.patchItem(itemRef, values.Map{"status": status, "reason": reason})
	if err != nil {
		return Item{}, err
	}
	topic := topicCompleted
	if status == statusFailed {
		topic = topicFailed
	}
	event = itemEvent(topic, queueRef, saved)
	return saved, nil
}

func itemEvent(topic string, queueRef values.Ref, item Item) events.Event {
	return events.Event{
		Topic: topic, Subject: queueRef,
		Payload: values.Map{"item": item.Ref(), "status": item.Status(), "reason": item.Reason()},
	}
}

// beginMutation begins a mutation. Its deferred closure publishes only
// after persistence and unlocking, because a subscriber may call back in.
func (e *engine) beginMutation(event *events.Event) func() {
	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		if e.bus != nil && event.Topic != "" {
			event.At = time.Now()
			e.bus.Emit(*event)
		}
	}
}
