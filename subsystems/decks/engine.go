package decks

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"

	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/messaging"
	"ofam.dev/matomeru/subsystems/values"
)

var (
	ErrInvalid       = errors.New("invalid deck operation")
	ErrDeckNotFound  = errors.New("deck not found")
	ErrEntryNotFound = errors.New("deck entry not found")
	ErrEmptyBatch    = errors.New("no pending deck entries")
)

type engine struct {
	reader  values.GraphReader
	writer  values.RecordWriter
	creator values.RecordCreator
	mail    *messaging.Messaging
	bus     *events.Events
	spawner Spawner
	baseURL string
	mu      sync.Mutex
}

func (e *engine) webURL(ref values.Ref) string {
	path := "/deck/" + url.PathEscape(ref.ID)
	if e == nil {
		return path
	}
	return e.baseURL + path
}

func (e *engine) emit(topic string, subject values.Ref, payload values.Map) {
	if e.bus != nil {
		e.bus.Emit(events.Event{Topic: topic, Subject: subject, Payload: payload})
	}
}

func (e *engine) create(spec DeckSpec) (Deck, error) {
	deck, err := e.storeDeck(spec)
	if err == nil {
		e.emitCreated(deck)
	}
	return deck, err
}

func (e *engine) emitCreated(deck Deck) {
	e.emit("deck.created", deck.Ref(), values.Map{"count": len(deck.Entries())})
}

func (e *engine) storeDeck(spec DeckSpec) (Deck, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.storeDeckLocked(spec, values.Ref{})
}

func (e *engine) storeDeckLocked(spec DeckSpec, source values.Ref) (Deck, error) {
	if strings.TrimSpace(spec.Title) == "" {
		return Deck{}, fmt.Errorf("%w: title is required", ErrInvalid)
	}
	for _, link := range []struct {
		kind string
		ref  values.Ref
	}{{"task", spec.Task}, {"lane", spec.Lane}, {"pane", spec.OriginPane}} {
		if !link.ref.IsZero() && (link.ref.Kind != link.kind || link.ref.ID == "") {
			return Deck{}, fmt.Errorf("%w: expected a %s reference, got %s", ErrInvalid, link.kind, link.ref)
		}
	}
	if err := validateActions(spec.DefaultActions); err != nil {
		return Deck{}, err
	}
	groupKeys := map[string]bool{"": true}
	for _, group := range spec.Groups {
		if err := validateGroup(group, groupKeys[group.Key]); err != nil {
			return Deck{}, err
		}
		groupKeys[group.Key] = true
	}

	entryFields := make([]values.Map, 0, len(spec.Entries))
	entryIDs := make(map[string]bool)
	for i, entry := range spec.Entries {
		if !groupKeys[entry.GroupKey] {
			return Deck{}, unknownGroup(entry.GroupKey)
		}
		if entry.ID != "" && entryIDs[entry.ID] {
			return Deck{}, fmt.Errorf("%w: duplicate entry ID %q", ErrInvalid, entry.ID)
		}
		entryIDs[entry.ID] = true
		fields, err := entryProperties(entry, spec.DefaultActions, i)
		if err != nil {
			return Deck{}, err
		}
		entryFields = append(entryFields, fields)
	}

	groups, err := json.Marshal(spec.Groups)
	if err != nil {
		return Deck{}, err
	}
	actions, err := json.Marshal(spec.DefaultActions)
	if err != nil {
		return Deck{}, err
	}
	fields := values.Map{
		"title": spec.Title, "description": spec.Description, "webUrl": spec.WebURL,
		"defaultActions": string(actions), "groups": string(groups),
	}
	putRef(fields, "parent", spec.Task)
	putRef(fields, "task", spec.Task)
	putRef(fields, "lane", spec.Lane)
	putRef(fields, "pane", spec.OriginPane)
	putRef(fields, "originPane", spec.OriginPane)

	putRef(fields, "sourcePage", source)
	record, err := e.creator.Create(DeckKind, fields)
	if err != nil {
		return Deck{}, err
	}
	created := []values.Ref{record.Ref()}
	for _, fields := range entryFields {
		entry, err := e.createEntry(record.Ref(), fields)
		if err != nil {
			return Deck{}, errors.Join(err, e.archiveCreated(created))
		}
		created = append(created, entry.Ref())
	}
	if !source.IsZero() {
		if _, err := e.writer.Relate(values.EdgeSource, record.Ref(), source); err != nil {
			return Deck{}, errors.Join(err, e.archiveCreated(created))
		}
	}
	deck, err := e.load(record.Ref())
	if err != nil {
		return Deck{}, errors.Join(err, e.archiveCreated(created))
	}
	return deck, nil
}

func (e *engine) archiveCreated(refs []values.Ref) error {
	var failed []error
	for _, ref := range slices.Backward(refs) {
		if _, err := e.writer.Archive(ref); err != nil {
			failed = append(failed, fmt.Errorf("archive incomplete %s: %w", ref, err))
		}
	}
	return errors.Join(failed...)
}

func (e *engine) open(ref values.Ref) (Deck, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.load(ref)
}

// load reads one consistent snapshot under the engine mutex.
func (e *engine) load(ref values.Ref) (Deck, error) {
	if ref.Kind != DeckKind || strings.TrimSpace(ref.ID) == "" {
		return Deck{}, fmt.Errorf("%w: expected a %s reference, got %s", ErrInvalid, DeckKind, ref)
	}
	record, err := e.reader.Load(ref)
	if err != nil {
		found, lookupErr := e.reader.Query(values.QuerySpec{Kind: DeckKind, Where: values.Map{"id": ref.ID}})
		if lookupErr == nil && found.Empty() {
			return Deck{}, fmt.Errorf("%w: %s", ErrDeckNotFound, ref)
		}
		return Deck{}, err
	}
	if record.Ref() != ref || record.Field("archiveStatus").DisplayText() == "archived" {
		return Deck{}, fmt.Errorf("%w: %s", ErrDeckNotFound, ref)
	}
	deck := Deck{record: record, engine: e}
	if err := readJSON(record, "groups", &deck.groups); err != nil {
		return Deck{}, err
	}
	if err := readJSON(record, "defaultActions", &deck.actions); err != nil {
		return Deck{}, err
	}
	entries, err := e.children(ref, EntryKind)
	if err != nil {
		return Deck{}, err
	}
	for _, record := range entries {
		entry := DeckEntry{record: record, engine: e}
		if err := readJSON(record, "actions", &entry.actions); err != nil {
			return Deck{}, err
		}
		if len(entry.actions) == 0 {
			entry.actions = deck.actions
		}
		deck.entries = append(deck.entries, entry)
	}
	slices.SortStableFunc(deck.entries, func(a, b DeckEntry) int {
		return cmp.Or(cmp.Compare(a.position(), b.position()), cmp.Compare(a.ID(), b.ID()))
	})
	return deck, nil
}

func (e *engine) children(ref values.Ref, kind string) ([]values.Record, error) {
	records, err := e.reader.Related(ref, kind)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(records), func(record values.Record) bool {
		return record.Kind() != kind || fieldRef(record, DeckKind) != ref ||
			record.Field("archiveStatus").DisplayText() == "archived"
	}), nil
}

func (e *engine) createEntry(deck values.Ref, fields values.Map) (values.Record, error) {
	fields[DeckKind] = deck
	fields["parent"] = deck
	return e.creator.Create(EntryKind, fields)
}

func (e *engine) addEntry(ref values.Ref, spec EntrySpec) (Deck, DeckEntry, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	deck, err := e.load(ref)
	if err != nil {
		return Deck{}, DeckEntry{}, err
	}
	if !deck.hasGroup(spec.GroupKey) {
		return Deck{}, DeckEntry{}, unknownGroup(spec.GroupKey)
	}
	position := 0
	if last := len(deck.entries) - 1; last >= 0 {
		position = deck.entries[last].position() + 1
	}
	spec.AddedByOwner = true
	fields, err := entryProperties(spec, deck.actions, position)
	if err != nil {
		return Deck{}, DeckEntry{}, err
	}
	created, err := e.createEntry(ref, fields)
	if err != nil {
		return Deck{}, DeckEntry{}, err
	}
	return e.reloadEntry(ref, created.Ref().ID)
}

func (e *engine) updateEntry(ref values.Ref, id string, patch EntryPatch) (Deck, DeckEntry, error) {
	deck, entry, answered, err := e.storeEntryPatch(ref, id, patch)
	if err == nil && answered {
		e.emit("deck.entry_answered", entry.Ref(), values.Map{"deck": ref})
	}
	return deck, entry, err
}

func (e *engine) storeEntryPatch(ref values.Ref, id string, patch EntryPatch) (Deck, DeckEntry, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	deck, err := e.load(ref)
	if err != nil {
		return Deck{}, DeckEntry{}, false, err
	}
	entry, found := deck.Entry(id)
	if !found {
		return Deck{}, DeckEntry{}, false, fmt.Errorf("%w: %s", ErrEntryNotFound, id)
	}
	fields, err := patch.properties(deck, entry)
	if err != nil {
		return Deck{}, DeckEntry{}, false, err
	}
	if len(fields) == 0 {
		return deck, entry, false, nil
	}
	if _, err := e.writer.Patch(entry.Ref(), fields); err != nil {
		return Deck{}, DeckEntry{}, false, err
	}
	next, updated, err := e.reloadEntry(ref, id)
	answered := (patch.Decision != nil && updated.IsDecided()) ||
		(patch.Notes != nil && strings.TrimSpace(updated.Notes()) != "")
	return next, updated, answered, err
}

func (e *engine) reloadEntry(ref values.Ref, id string) (Deck, DeckEntry, error) {
	deck, err := e.load(ref)
	if err != nil {
		return Deck{}, DeckEntry{}, err
	}
	entry, found := deck.Entry(id)
	if !found {
		return Deck{}, DeckEntry{}, fmt.Errorf("%w after write: %s", ErrEntryNotFound, id)
	}
	return deck, entry, nil
}

func (e *engine) removeEntry(ref values.Ref, id string) (Deck, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	deck, err := e.load(ref)
	if err != nil {
		return Deck{}, err
	}
	entry, found := deck.Entry(id)
	if !found {
		return Deck{}, fmt.Errorf("%w: %s", ErrEntryNotFound, id)
	}
	if !entry.IsOwnerAdded() {
		return Deck{}, fmt.Errorf("%w: only owner-added cards may be removed here", ErrInvalid)
	}
	if _, err := e.writer.Archive(entry.Ref()); err != nil {
		return Deck{}, err
	}
	return e.load(ref)
}

func (e *engine) addGroup(ref values.Ref, group GroupSpec) (Deck, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	deck, err := e.load(ref)
	if err != nil {
		return Deck{}, err
	}
	if err := validateGroup(group, deck.hasGroup(group.Key)); err != nil {
		return Deck{}, err
	}
	groups, err := json.Marshal(append(deck.groups, group))
	if err != nil {
		return Deck{}, err
	}
	if _, err := e.writer.Patch(ref, values.Map{"groups": string(groups)}); err != nil {
		return Deck{}, err
	}
	return e.load(ref)
}

func (d Deck) hasGroup(key string) bool {
	return key == "" || slices.ContainsFunc(d.groups, func(group GroupSpec) bool { return group.Key == key })
}

func putRef(fields values.Map, name string, ref values.Ref) {
	if !ref.IsZero() {
		fields[name] = ref
	}
}

func readJSON(record values.Record, field string, out any) error {
	if text := record.Field(field).DisplayText(); text != "" {
		if err := json.Unmarshal([]byte(text), out); err != nil {
			return fmt.Errorf("decode %s %s: %w", record.Ref(), field, err)
		}
	}
	return nil
}

func numberField(record values.Record, name string) int {
	switch number := record.Field(name).Value.(type) {
	case int:
		return number
	case int64:
		return int(number)
	case float64:
		return int(number)
	}
	return 0
}
