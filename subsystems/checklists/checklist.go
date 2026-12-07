package checklists

import (
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

// Checklist is a snapshot of a living checklist. Mutations use the current
// stored state and return the resulting snapshot.
type Checklist struct {
	record values.Record
	items  ChecklistItems
	engine *engine
}

func newChecklist(record values.Record, items ChecklistItems, e *engine) Checklist {
	return Checklist{record: record, items: items, engine: e}
}

func (c Checklist) Ref() values.Ref        { return c.record.Ref() }
func (c Checklist) Title() string          { return c.record.Title() }
func (c Checklist) Description() string    { return c.record.Field("description").DisplayText() }
func (c Checklist) OwnerKind() string      { return c.record.Field("ownerKind").DisplayText() }
func (c Checklist) Items() ChecklistItems  { return slices.Clone(c.items) }
func (c Checklist) Progress() ProgressView { return NewProgress(c) }
func (c Checklist) IsDone() bool           { return c.Progress().IsComplete() }
func (c Checklist) Empty() bool            { return c.Progress().IsEmpty() }

func (c Checklist) isArchived() bool {
	return c.record.Field("archiveStatus").DisplayText() == statusArchived
}

// Item looks up an active item by its ID in this snapshot.
func (c Checklist) Item(id string) (ChecklistItem, bool) {
	for _, item := range c.items {
		if item.ID() == id {
			return item, true
		}
	}
	return ChecklistItem{}, false
}

// AddItem appends an item and updates the checklist's progress.
func (c Checklist) AddItem(spec ItemSpec) (Checklist, ChecklistItem, error) {
	return c.engine.addItem(c.Ref(), spec)
}

// ToggleItem toggles the item and updates the checklist's progress.
func (c Checklist) ToggleItem(itemID string) (Checklist, error) {
	next, _, err := c.engine.changeChecked(c.Ref(), itemID, toggleChecked)
	return next, err
}

// ReorderItem moves the item to a zero-based position.
func (c Checklist) ReorderItem(itemID string, toIndex int) (Checklist, error) {
	return c.engine.reorderItem(c.Ref(), itemID, toIndex)
}

// AnnotateItem replaces an item's notes.
func (c Checklist) AnnotateItem(itemID, notes string) (Checklist, error) {
	next, _, err := c.engine.setItem(c.Ref(), itemID, "notes", notes)
	return next, err
}

// RemoveItem archives the item while retaining its history.
func (c Checklist) RemoveItem(itemID string) (Checklist, error) {
	return c.engine.removeItem(c.Ref(), itemID)
}

// Archive moves the checklist to the archive.
func (c Checklist) Archive() (Checklist, error) {
	return c.engine.setArchived(c.Ref(), true)
}

// Restore returns an archived checklist to the active collection.
func (c Checklist) Restore() (Checklist, error) {
	return c.engine.setArchived(c.Ref(), false)
}

func (c Checklist) withItems(items ChecklistItems) Checklist {
	c.items = items
	return c
}

func (c Checklist) withRecord(record values.Record) Checklist {
	c.record = record
	return c
}
