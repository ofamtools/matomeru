package decks

import (
	"net/url"
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

// Deck is a snapshot of a review deck. Mutations return a refreshed snapshot.
type Deck struct {
	engine  *engine
	record  values.Record
	groups  []GroupSpec
	actions []ActionChoice
	entries DeckEntries
}

func (d Deck) Ref() values.Ref                { return d.record.Ref() }
func (d Deck) Title() string                  { return d.record.Title() }
func (d Deck) Description() string            { return d.record.Field("description").DisplayText() }
func (d Deck) OriginPane() values.Ref         { return fieldRef(d.record, "originPane") }
func (d Deck) Task() values.Ref               { return fieldRef(d.record, "task") }
func (d Deck) Lane() values.Ref               { return fieldRef(d.record, "lane") }
func (d Deck) Entries() DeckEntries           { return slices.Clone(d.entries) }
func (d Deck) DefaultActions() []ActionChoice { return slices.Clone(d.actions) }

func (d Deck) WebURL() string {
	if stored := d.record.Field("webUrl").DisplayText(); stored != "" {
		return stored
	}
	return "/deck/" + url.PathEscape(d.Ref().ID)
}

func (d Deck) Entry(id string) (DeckEntry, bool) {
	for _, entry := range d.entries {
		if entry.ID() == id {
			return entry, true
		}
	}
	return DeckEntry{}, false
}

func (d Deck) Groups() []DeckGroup  { return groupEntries(d.groups, d.entries) }
func (d Deck) DecidedCount() int    { return d.entries.count(DeckEntry.IsDecided) }
func (d Deck) UndecidedCount() int  { return len(d.entries) - d.DecidedCount() }
func (d Deck) PendingCount() int    { return d.entries.count(DeckEntry.IsPendingSubmit) }
func (d Deck) HasPending() bool     { return d.PendingCount() != 0 }
func (d Deck) OwnerAddedCount() int { return d.entries.count(DeckEntry.IsOwnerAdded) }

func (d Deck) Decide(entryID, actionID string) (Deck, error) {
	next, _, err := d.UpdateEntry(entryID, EntryPatch{Decision: &actionID})
	return next, err
}

func (d Deck) ClearDecision(entryID string) (Deck, error) { return d.Decide(entryID, "") }

func (d Deck) Annotate(entryID, notes string) (Deck, error) {
	next, _, err := d.UpdateEntry(entryID, EntryPatch{Notes: &notes})
	return next, err
}

func (d Deck) UpdateEntry(entryID string, patch EntryPatch) (Deck, DeckEntry, error) {
	return d.engine.updateEntry(d.Ref(), entryID, patch)
}

func (d Deck) AddEntry(spec EntrySpec) (Deck, DeckEntry, error) {
	return d.engine.addEntry(d.Ref(), spec)
}

func (d Deck) RemoveCustomEntry(entryID string) (Deck, error) {
	return d.engine.removeEntry(d.Ref(), entryID)
}

func (d Deck) AddGroup(group GroupSpec) (Deck, error) { return d.engine.addGroup(d.Ref(), group) }

func (d Deck) Submit(target SubmitTarget) (Submission, error) {
	return d.engine.submit(d.Ref(), target)
}

func fieldRef(record values.Record, name string) values.Ref {
	ref, _ := record.Field(name).AsRef()
	return ref
}
