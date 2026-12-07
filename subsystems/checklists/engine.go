package checklists

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sync"

	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/values"
)

const (
	checklistKind = "checklist"
	itemKind      = "checklist_item"

	statusActive   = "active"
	statusDone     = "done"
	statusArchived = "archived"

	topicCreated   = "checklist.created"
	topicToggled   = "checklist.item_toggled"
	topicCompleted = "checklist.completed"
)

// An engine serializes its aggregate mutations so stale snapshots can edit
// the same checklist without overwriting another edit's rollup.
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

func (e *engine) create(spec ChecklistSpec) (Checklist, error) {
	emit, finish := e.beginMutation()
	defer finish()

	owner := spec.OwnerKind
	if owner == "" {
		owner = "shared"
	}
	rec, err := e.creator.Create(checklistKind, values.Map{
		"title": spec.Title, "description": spec.Description, "ownerKind": owner,
		"status": statusActive, "doneCount": 0, "totalCount": 0,
	})
	if err != nil {
		return Checklist{}, err
	}
	empty := newChecklist(rec, nil, e)
	items := make(ChecklistItems, 0, len(spec.Items))
	for index, itemSpec := range spec.Items {
		item, err := e.createItem(empty.Ref(), itemSpec, index)
		if err != nil {
			return Checklist{}, errors.Join(err, e.archiveCreated(empty.Ref(), items))
		}
		items = append(items, item)
	}
	next, err := e.syncCounts(empty, items)
	if err != nil {
		return Checklist{}, errors.Join(err, e.archiveCreated(empty.Ref(), items))
	}
	emit(events.Event{Topic: topicCreated, Subject: next.Ref()})
	emitCompletion(empty, next, emit)
	return next, nil
}

// archiveCreated compensates for a failed creation using the same record
// lifecycle as remove and archive. Failed writes remain in store history.
func (e *engine) archiveCreated(ref values.Ref, items ChecklistItems) error {
	_, err := e.writer.Archive(ref)
	for _, item := range items {
		_, itemErr := e.writer.Archive(item.Ref())
		err = errors.Join(err, itemErr)
	}
	return err
}

func (e *engine) open(ref values.Ref) (Checklist, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.load(ref)
}

func (e *engine) load(ref values.Ref) (Checklist, error) {
	if ref.Kind != checklistKind || ref.ID == "" {
		return Checklist{}, fmt.Errorf("checklists: expected a checklist reference, got %s", ref)
	}
	rec, err := e.reader.Load(ref)
	if err != nil {
		return Checklist{}, err
	}
	children, err := e.reader.Related(ref, itemKind)
	if err != nil {
		return Checklist{}, err
	}
	items := make(ChecklistItems, 0, len(children))
	for _, child := range children {
		parent, _ := child.Field("parent").AsRef()
		if child.Kind() == itemKind && parent == ref && child.Field("archiveStatus").DisplayText() != statusArchived {
			items = append(items, newChecklistItem(child, ref, e))
		}
	}
	slices.SortFunc(items, comparePosition)
	return newChecklist(rec, items, e), nil
}

func comparePosition(a, b ChecklistItem) int {
	if order := cmp.Compare(a.Order(), b.Order()); order != 0 {
		return order
	}
	return cmp.Compare(a.ID(), b.ID())
}

func (e *engine) query(spec values.QuerySpec) (values.RecordSet, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	spec.Kind = checklistKind
	return e.reader.Query(spec)
}

// beginMutation keeps persistence and rollups together. Events reach
// subscribers after unlocking because a subscriber can edit a checklist.
func (e *engine) beginMutation() (func(events.Event), func()) {
	e.mu.Lock()
	var pending []events.Event
	return func(event events.Event) {
			pending = append(pending, event)
		}, func() {
			e.mu.Unlock()
			if e.bus != nil {
				for _, event := range pending {
					e.bus.Emit(event)
				}
			}
		}
}

func (e *engine) createItem(ref values.Ref, spec ItemSpec, order int) (ChecklistItem, error) {
	rec, err := e.creator.Create(itemKind, values.Map{
		"parent": ref, "title": spec.Title, "notes": spec.Notes,
		"assignee": spec.Assignee, "checked": spec.Checked, "order": order,
	})
	if err != nil {
		return ChecklistItem{}, err
	}
	return newChecklistItem(rec, ref, e), nil
}

func (e *engine) addItem(ref values.Ref, spec ItemSpec) (Checklist, ChecklistItem, error) {
	emit, finish := e.beginMutation()
	defer finish()
	current, err := e.load(ref)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	items := current.Items()
	order := 0
	if len(items) > 0 {
		order = items[len(items)-1].Order() + 1
	}
	item, err := e.createItem(ref, spec, order)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	next, err := e.syncCounts(current, append(items, item))
	if err != nil {
		_, rollback := e.writer.Archive(item.Ref())
		return Checklist{}, ChecklistItem{}, errors.Join(err, rollback)
	}
	emitCompletion(current, next, emit)
	return next, item, nil
}

func (e *engine) changeChecked(ref values.Ref, itemID string, change func(bool) bool) (Checklist, ChecklistItem, error) {
	emit, finish := e.beginMutation()
	defer finish()
	current, index, err := e.loadItem(ref, itemID)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	items := current.Items()
	prior := items[index]
	checked := change(prior.IsChecked())
	if checked == prior.IsChecked() {
		return current, prior, nil
	}
	item, err := e.writeItem(ref, prior, "checked", checked)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	items[index] = item
	next, err := e.syncCounts(current, items)
	if err != nil {
		_, rollback := e.writeItem(ref, item, "checked", prior.IsChecked())
		return Checklist{}, ChecklistItem{}, errors.Join(err, rollback)
	}
	emit(events.Event{
		Topic: topicToggled, Subject: ref,
		Payload: values.Map{"item": item.Ref(), "checked": checked},
	})
	emitCompletion(current, next, emit)
	return next, item, nil
}

func (e *engine) setItem(ref values.Ref, itemID, field string, value any) (Checklist, ChecklistItem, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	current, index, err := e.loadItem(ref, itemID)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	items := current.Items()
	item, err := e.writeItem(ref, items[index], field, value)
	if err != nil {
		return Checklist{}, ChecklistItem{}, err
	}
	items[index] = item
	return current.withItems(items), item, nil
}

func (e *engine) writeItem(ref values.Ref, item ChecklistItem, field string, value any) (ChecklistItem, error) {
	saved, err := e.writer.Patch(item.Ref(), values.Map{field: value})
	if err != nil {
		return ChecklistItem{}, err
	}
	return newChecklistItem(saved.Record(), ref, e), nil
}

func (e *engine) loadItem(ref values.Ref, itemID string) (Checklist, int, error) {
	current, err := e.load(ref)
	if err != nil {
		return Checklist{}, 0, err
	}
	index := slices.IndexFunc(current.Items(), func(item ChecklistItem) bool { return item.ID() == itemID })
	if index < 0 {
		return Checklist{}, 0, fmt.Errorf("checklists: item %q does not belong to %s", itemID, ref)
	}
	return current, index, nil
}

func (e *engine) reorderItem(ref values.Ref, itemID string, toIndex int) (Checklist, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	current, index, err := e.loadItem(ref, itemID)
	if err != nil {
		return Checklist{}, err
	}
	items := current.Items()
	if toIndex < 0 || toIndex >= len(items) {
		return Checklist{}, fmt.Errorf("checklists: item position %d outside 0–%d", toIndex, len(items)-1)
	}
	if index == toIndex {
		return current, nil
	}
	item := items[index]
	items = slices.Insert(slices.Delete(items, index, index+1), toIndex, item)
	if err := e.writeOrder(ref, items); err != nil {
		return Checklist{}, err
	}
	return current.withItems(items), nil
}

func (e *engine) writeOrder(ref values.Ref, items ChecklistItems) error {
	var prior ChecklistItems
	for index, item := range items {
		if item.Order() == index {
			continue
		}
		next, err := e.writeItem(ref, item, "order", index)
		if err != nil {
			for _, changed := range prior {
				_, rollback := e.writeItem(ref, changed, "order", changed.Order())
				err = errors.Join(err, rollback)
			}
			return err
		}
		prior = append(prior, item)
		items[index] = next
	}
	return nil
}

func (e *engine) removeItem(ref values.Ref, itemID string) (Checklist, error) {
	emit, finish := e.beginMutation()
	defer finish()
	current, index, err := e.loadItem(ref, itemID)
	if err != nil {
		return Checklist{}, err
	}
	items := current.Items()
	item := items[index]
	if _, err := e.writer.Archive(item.Ref()); err != nil {
		return Checklist{}, err
	}
	next, err := e.syncCounts(current, slices.Delete(items, index, index+1))
	if err != nil {
		_, rollback := e.writer.Restore(item.Ref())
		return Checklist{}, errors.Join(err, rollback)
	}
	emitCompletion(current, next, emit)
	return next, nil
}

func (e *engine) setArchived(ref values.Ref, archived bool) (Checklist, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	current, err := e.load(ref)
	if err != nil {
		return Checklist{}, err
	}
	saved, err := e.changeArchive(ref, archived)
	if err != nil {
		return Checklist{}, err
	}
	next, err := e.syncCounts(current.withRecord(saved.Record()), current.Items())
	if err != nil {
		_, rollback := e.changeArchive(ref, current.isArchived())
		return Checklist{}, errors.Join(err, rollback)
	}
	return next, nil
}

func (e *engine) changeArchive(ref values.Ref, archived bool) (values.SaveResult, error) {
	if archived {
		return e.writer.Archive(ref)
	}
	return e.writer.Restore(ref)
}

func (e *engine) syncCounts(current Checklist, items ChecklistItems) (Checklist, error) {
	next := current.withItems(items)
	progress := NewProgress(next)
	status := statusActive
	switch {
	case next.isArchived():
		status = statusArchived
	case progress.IsComplete():
		status = statusDone
	}
	saved, err := e.writer.Patch(next.Ref(), values.Map{
		"doneCount": progress.DoneCount(), "totalCount": progress.TotalCount(), "status": status,
	})
	if err != nil {
		return Checklist{}, err
	}
	return next.withRecord(saved.Record()), nil
}

func emitCompletion(before, after Checklist, emit func(events.Event)) {
	progress := after.Progress()
	if !before.IsDone() && progress.IsComplete() {
		emit(events.Event{
			Topic: topicCompleted, Subject: after.Ref(),
			Payload: values.Map{"doneCount": progress.DoneCount(), "totalCount": progress.TotalCount()},
		})
	}
}
