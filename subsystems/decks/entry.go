package decks

import (
	"encoding/json"
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

// DeckEntry is one stored card with its inherited action choices.
type DeckEntry struct {
	engine  *engine
	record  values.Record
	actions []ActionChoice
}

func (e DeckEntry) ID() string          { return e.Ref().ID }
func (e DeckEntry) Ref() values.Ref     { return e.record.Ref() }
func (e DeckEntry) GroupKey() string    { return e.record.Field("groupKey").DisplayText() }
func (e DeckEntry) Title() string       { return e.record.Field("title").DisplayText() }
func (e DeckEntry) Subtitle() string    { return e.record.Field("subtitle").DisplayText() }
func (e DeckEntry) Description() string { return e.record.Field("description").DisplayText() }
func (e DeckEntry) Notes() string       { return e.record.Field("notes").DisplayText() }
func (e DeckEntry) Meta() values.Map {
	var meta values.Map
	_ = json.Unmarshal([]byte(e.record.Field("meta").DisplayText()), &meta)
	return meta
}

func (e DeckEntry) Actions() []ActionChoice { return slices.Clone(e.actions) }

func (e DeckEntry) Decision() (ActionChoice, bool) {
	return actionByID(e.actions, e.record.Field("decision").DisplayText())
}

func (e DeckEntry) IsDecided() bool   { _, ok := e.Decision(); return ok }
func (e DeckEntry) IsUndecided() bool { return !e.IsDecided() }

func (e DeckEntry) IsOwnerAdded() bool {
	added, _ := e.record.Field("addedByOwner").AsBool()
	return added
}

func (e DeckEntry) IsSubmitted() bool { return !fieldRef(e.record, "submission").IsZero() }

// IsPendingSubmit tracks first submission of an entry. Later edits are kept on
// the card and leave the already delivered snapshot of that card intact.
func (e DeckEntry) IsPendingSubmit() bool {
	return !e.IsSubmitted() && (e.IsDecided() || e.IsOwnerAdded() || strings.TrimSpace(e.Notes()) != "")
}

func (e DeckEntry) Decide(actionID string) (DeckEntry, error) {
	_, next, err := e.engine.updateEntry(e.deckRef(), e.ID(), EntryPatch{Decision: &actionID})
	return next, err
}

func (e DeckEntry) ClearDecision() (DeckEntry, error) { return e.Decide("") }

func (e DeckEntry) Annotate(notes string) (DeckEntry, error) {
	_, next, err := e.engine.updateEntry(e.deckRef(), e.ID(), EntryPatch{Notes: &notes})
	return next, err
}

func (e DeckEntry) deckRef() values.Ref { return fieldRef(e.record, DeckKind) }
func (e DeckEntry) position() int       { return numberField(e.record, "position") }

func actionByID(actions []ActionChoice, id string) (ActionChoice, bool) {
	for _, action := range actions {
		if action.ID == id && id != "" {
			return action, true
		}
	}
	return ActionChoice{}, false
}

// DeckEntries is an ordered collection of cards.
type DeckEntries []DeckEntry

func (entries DeckEntries) count(match func(DeckEntry) bool) int {
	count := 0
	for _, entry := range entries {
		if match(entry) {
			count++
		}
	}
	return count
}

// DeckGroup describes one group and its entries in presentation order.
type DeckGroup struct {
	spec    GroupSpec
	order   int
	entries DeckEntries
}

func (g DeckGroup) Key() string          { return g.spec.Key }
func (g DeckGroup) Label() string        { return g.spec.Label }
func (g DeckGroup) Description() string  { return g.spec.Description }
func (g DeckGroup) Order() int           { return g.order }
func (g DeckGroup) Entries() DeckEntries { return slices.Clone(g.entries) }
func (g DeckGroup) TotalCount() int      { return len(g.entries) }
func (g DeckGroup) DecidedCount() int    { return g.entries.count(DeckEntry.IsDecided) }
func (g DeckGroup) UndecidedCount() int  { return g.TotalCount() - g.DecidedCount() }
func (g DeckGroup) IsComplete() bool     { return g.UndecidedCount() == 0 }

func groupEntries(specs []GroupSpec, entries DeckEntries) []DeckGroup {
	groups := make([]DeckGroup, 0, len(specs))
	index := make(map[string]int, len(specs))
	for _, spec := range specs {
		index[spec.Key] = len(groups)
		groups = append(groups, DeckGroup{spec: spec, order: len(groups)})
	}
	for _, entry := range entries {
		key := entry.GroupKey()
		i, ok := index[key]
		if !ok {
			label := key
			if label == "" {
				label = "Ungrouped"
			}
			i = len(groups)
			index[key] = i
			groups = append(groups, DeckGroup{spec: GroupSpec{Key: key, Label: label}, order: i})
		}
		groups[i].entries = append(groups[i].entries, entry)
	}
	return groups
}
