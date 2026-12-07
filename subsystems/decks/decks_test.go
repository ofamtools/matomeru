package decks_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"ofam.dev/matomeru/subsystems/decks"
	"ofam.dev/matomeru/subsystems/events"
	"ofam.dev/matomeru/subsystems/messaging"
	"ofam.dev/matomeru/subsystems/values"
)

func TestDeckViewAndAtomicCardEdit(t *testing.T) {
	store := newMemoryStore()
	bus := events.New()
	service := decks.New(store, store, store, nil, bus, nil)
	deck := createDeck(t, service)

	filtered := decks.Search(deck, "git diff").Entries()
	assertIDs(t, filtered, "diff")
	assertIDs(t, decks.Search(deck, "repository").Entries(), "diff")
	assertIDs(t, decks.InGroup(deck, "record").Entries(), "pin", "archive")
	assertIDs(t, decks.SortBy(deck, "title", true).Entries(), "pin", "terminal", "diff", "archive")

	highlight := decks.Highlight(deck, "Pane & Terminal")
	assertIDs(t, highlight.Entries(), "pin", "archive", "diff", "terminal")
	assertIDs(t, highlight.Highlighted(), "terminal")
	if !highlight.IsHighlighted("terminal") || highlight.IsHighlighted("archive") {
		t.Fatal("highlight membership does not match the highlighted projection")
	}
	entry, _ := deck.Entry("diff")
	meta := entry.Meta()
	meta["repository"].(map[string]any)["name"] = "changed"
	if entry.Meta()["repository"].(map[string]any)["name"] != "matomeru" {
		t.Fatal("entry exposes mutable nested metadata")
	}
	entries := deck.Entries()
	entries[0] = decks.DeckEntry{}
	if _, found := deck.Entry("pin"); !found {
		t.Fatal("deck exposes mutable entries")
	}

	decision, notes := "ship", "Keep the keyboard shortcut."
	next, edited, err := deck.UpdateEntry("diff", decks.EntryPatch{Decision: &decision, Notes: &notes})
	if err != nil {
		t.Fatal(err)
	}
	if !edited.IsDecided() || !edited.IsPendingSubmit() || edited.Notes() != notes {
		t.Fatalf("combined update = %#v", edited)
	}
	assertIDs(t, decks.OnlyDecided(next).Entries(), "diff")
	assertIDs(t, decks.OnlyUndecided(next).Entries(), "pin", "archive", "terminal")
	if deck.DecidedCount() != 0 || next.DecidedCount() != 1 {
		t.Fatal("mutating an entry changed the prior snapshot")
	}

	bad, replaced := "unknown", "overwritten"
	_, _, err = next.UpdateEntry("diff", decks.EntryPatch{Decision: &bad, Notes: &replaced})
	if !errors.Is(err, decks.ErrInvalid) {
		t.Fatalf("invalid action returned %v", err)
	}
	persisted, err := service.Open(deck.Ref())
	if err != nil {
		t.Fatal(err)
	}
	updated, _ := persisted.Entry("diff")
	if updated.Notes() != notes {
		t.Fatal("invalid decision applied the rest of its patch")
	}
	cleared, err := updated.ClearDecision()
	if err != nil || !cleared.IsUndecided() || !cleared.IsPendingSubmit() {
		t.Fatalf("notes alone must stay pending after decision is cleared: %v", err)
	}
	if got := bus.History(); len(got) != 2 || got[0].Topic != "deck.created" || got[1].Topic != "deck.entry_answered" {
		t.Fatalf("event history = %v", got)
	}
}

func TestDeckPartialSubmitAndMail(t *testing.T) {
	store := newMemoryStore()
	mail := messaging.New(store, store)
	bus := events.New()
	spawner := &recordingSpawner{pane: values.Ref{Kind: "pane", ID: "spawned"}}
	service := decks.New(store, store, store, mail, bus, spawner)
	deck := createDeck(t, service)
	decided, err := deck.Decide("pin", "ship")
	if err != nil {
		t.Fatal(err)
	}
	annotated, err := decided.Annotate("diff", "Needs tests")
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := annotated.AddGroup(decks.GroupSpec{Key: "owner", Label: "Owner requests"})
	if err != nil {
		t.Fatal(err)
	}
	withOwner, owner, err := grouped.AddEntry(decks.EntrySpec{GroupKey: "owner", Title: "Add setting option"})
	if err != nil {
		t.Fatal(err)
	}
	next, extra, err := withOwner.AddEntry(decks.EntrySpec{Title: "Remove this card"})
	if err != nil {
		t.Fatal(err)
	}
	next, err = next.RemoveCustomEntry(extra.ID())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := next.RemoveCustomEntry("archive"); !errors.Is(err, decks.ErrInvalid) {
		t.Fatalf("removing original card = %v", err)
	}
	assertIDs(t, decks.OnlyOwnerAdded(next).Entries(), owner.ID())
	batch := decks.NewBatch(next)
	if batch.Empty() || batch.Count() != 3 || !next.HasPending() || next.PendingCount() != 3 {
		t.Fatalf("pending counts: batch %d, deck %d", batch.Count(), next.PendingCount())
	}
	if got := batch.SummaryMarkdown(); !strings.Contains(got, "## Owner requests") || !strings.Contains(got, "Needs tests") {
		t.Errorf("missing group or notes in %q", got)
	}
	assertIDs(t, batch.Pending(), "pin", "diff", owner.ID())
	encoded, err := batch.PayloadJSON()
	if err != nil {
		t.Fatal(err)
	}

	first, err := next.Submit(decks.SubmitTarget{})
	if err != nil {
		t.Fatal(err)
	}
	assertDelivery(t, store, mail, first, deck.OriginPane(), 3)
	doc, _ := store.Load(first.Document())
	if doc.Field("payload").DisplayText() != string(encoded) {
		t.Fatal("submission dossier does not contain frozen batch payload")
	}
	if ref, ok := doc.Field("review_submission").AsRef(); !ok || ref != first.Ref() {
		t.Fatalf("dossier lineage = %v, want %s", ref, first.Ref())
	}
	after, err := service.Open(deck.Ref())
	if err != nil {
		t.Fatal(err)
	}
	pin, _ := after.Entry("pin")
	archive, _ := after.Entry("archive")
	if !pin.IsSubmitted() || archive.IsSubmitted() || !archive.IsUndecided() || after.HasPending() {
		t.Fatal("partial submit did not keep untouched cards available")
	}
	if _, err := service.Submit(deck.Ref(), decks.SubmitTarget{}); !errors.Is(err, decks.ErrEmptyBatch) {
		t.Fatalf("empty batch = %v", err)
	}
	after, err = after.Annotate("pin", "Add note after delivery")
	if err != nil || after.HasPending() {
		t.Fatalf("editing a sent card must update the card while preserving first submission history: %v", err)
	}
	approved, err := after.Decide("archive", "ship")
	if err != nil {
		t.Fatal(err)
	}
	target := decks.SubmitTarget{Mode: decks.TargetNewAgent, Harness: "codex-sol", Cwd: "/tmp/review", Note: "Continue triage"}
	second, err := approved.Submit(target)
	if err != nil {
		t.Fatal(err)
	}
	assertDelivery(t, store, mail, second, spawner.pane, 1)
	if !slices.Equal(spawner.targets, []decks.SubmitTarget{target}) {
		t.Fatalf("spawn targets = %#v", spawner.targets)
	}
	lastEvents := bus.History()
	if lastEvents[len(lastEvents)-1].Topic != "deck.submitted" {
		t.Fatalf("submission event = %#v", lastEvents[len(lastEvents)-1])
	}
}

func TestDeckSubmissionResumesAfterMailCheckpointFailure(t *testing.T) {
	store := newMemoryStore()
	mail := messaging.New(store, store)
	deck := createDeck(t, decks.New(store, store, store, mail, nil, nil))
	answered, err := deck.Decide("pin", "ship")
	if err != nil {
		t.Fatal(err)
	}
	store.failedSubmissionField = "message"
	if _, err := answered.Submit(decks.SubmitTarget{}); !errors.Is(err, errCheckpoint) {
		t.Fatalf("failed checkpoint returned %v", err)
	}

	fresh := decks.New(store, store, store, mail, nil, nil)
	var group sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		group.Go(func() {
			_, err := fresh.Submit(deck.Ref(), decks.SubmitTarget{})
			results <- err
		})
	}
	group.Wait()
	close(results)
	var ok, empty int
	for err := range results {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, decks.ErrEmptyBatch):
			empty++
		default:
			t.Fatalf("retry returned %v", err)
		}
	}
	if ok != 1 || empty != 1 {
		t.Fatalf("concurrent retries: success=%d empty=%d", ok, empty)
	}
	inbox, err := mail.Inbox(deck.OriginPane().ID, false)
	if err != nil || inbox.Len() != 1 {
		t.Fatalf("mail after retry: %d, %v", inbox.Len(), err)
	}
	docs, err := store.Query(values.QuerySpec{Kind: "document"})
	if err != nil || docs.Len() != 1 {
		t.Fatalf("documents after retry: %d, %v", docs.Len(), err)
	}
}

func TestDeckSpawnRetryUsesPersistedSubmissionKey(t *testing.T) {
	store := newMemoryStore()
	mail := messaging.New(store, store)
	spawner := &recordingSpawner{pane: values.Ref{Kind: "pane", ID: "spawned"}}
	deck := createDeck(t, decks.New(store, store, store, mail, nil, spawner))
	deck, err := deck.Decide("terminal", "ship")
	if err != nil {
		t.Fatal(err)
	}
	selection := decks.SubmitTarget{Mode: decks.TargetNewAgent, Harness: "codex-astra"}
	store.failedSubmissionField = "targetPane"
	if _, err := deck.Submit(selection); !errors.Is(err, errCheckpoint) {
		t.Fatalf("target checkpoint returned %v", err)
	}
	fresh := decks.New(store, store, store, mail, nil, spawner)
	result, err := fresh.Submit(deck.Ref(), selection)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(spawner.keys, []values.Ref{result.Ref(), result.Ref()}) || len(spawner.targets) != 1 {
		t.Fatalf("retry spawn keys %v, distinct spawns %v", spawner.keys, spawner.targets)
	}
	assertDelivery(t, store, mail, result, spawner.pane, 1)
}

func createDeck(t *testing.T, service *decks.Decks) decks.Deck {
	t.Helper()
	deck, err := service.Create(decks.DeckSpec{
		Title: "Missing Verbs", Description: "Review migration", OriginPane: values.Ref{Kind: "pane", ID: "original"},
		Task: values.Ref{Kind: "task", ID: "task"}, Lane: values.Ref{Kind: "lane", ID: "lane"},
		DefaultActions: []decks.ActionChoice{{ID: "ship", Label: "Ship", Description: "Port this verb", Tone: "success"}},
		Groups: []decks.GroupSpec{
			{Key: "record", Label: "Record Actions"}, {Key: "files", Label: "Files & Directories"}, {Key: "pane", Label: "Pane & Terminal"},
		},
		Entries: []decks.EntrySpec{
			{ID: "pin", GroupKey: "record", Title: "Record Pin"},
			{ID: "archive", GroupKey: "record", Title: "Archive"},
			{ID: "diff", GroupKey: "files", Title: "Files Diff", Description: "Preview git diff",
				Meta: values.Map{"repository": values.Map{"name": "matomeru"}}},
			{ID: "terminal", GroupKey: "pane", Title: "Open Terminal"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return deck
}

func assertIDs(t *testing.T, entries decks.DeckEntries, want ...string) {
	t.Helper()
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID())
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("cards = %v, want %v", ids, want)
	}
}

func assertDelivery(t *testing.T, store *memoryStore, mail *messaging.Messaging, submission decks.Submission, target values.Ref, count int) {
	t.Helper()
	if submission.Target() != target || submission.Count() != count || submission.Document().Kind != "document" {
		t.Fatalf("submission target %s, count %d, document %s", submission.Target(), submission.Count(), submission.Document())
	}
	inbox, err := mail.Inbox(target.ID, true)
	if err != nil || inbox.Len() != 1 {
		t.Fatalf("inbox %s = %d, %v", target, inbox.Len(), err)
	}
	message, _ := inbox.First()
	if message.Ref() != submission.Message() || message.Field("msgKind").DisplayText() != "request" ||
		!strings.Contains(message.Field("body").DisplayText(), submission.Document().String()) {
		t.Fatalf("message %s does not carry the submission dossier", message.Ref())
	}
	if from, _ := message.Field("fromPane").AsRef(); from.ID != "original" {
		t.Fatalf("message sender = %s", from)
	}
	for _, kind := range []string{"document", "review_submission"} {
		var rec values.Record
		switch kind {
		case "document":
			rec, err = store.Load(submission.Document())
		case "review_submission":
			rec, err = store.Load(submission.Ref())
		}
		if err != nil || !json.Valid([]byte(rec.Field("payload").DisplayText())) {
			t.Fatalf("%s payload missing or invalid: %v", kind, err)
		}
	}
}

type recordingSpawner struct {
	pane    values.Ref
	targets []decks.SubmitTarget
	keys    []values.Ref
}

func (s *recordingSpawner) Spawn(submission values.Ref, target decks.SubmitTarget) (values.Ref, error) {
	s.keys = append(s.keys, submission)
	if !slices.Contains(s.keys[:len(s.keys)-1], submission) {
		s.targets = append(s.targets, target)
	}
	return s.pane, nil
}

var errCheckpoint = errors.New("submission checkpoint interrupted")

type memoryStore struct {
	records               map[values.Ref]values.Record
	rev                   int64
	failedSubmissionField string
}

func newMemoryStore() *memoryStore {
	return &memoryStore{records: make(map[values.Ref]values.Record)}
}

func (s *memoryStore) Load(ref values.Ref) (values.Record, error) {
	record, ok := s.records[ref]
	if !ok {
		return values.Record{}, fmt.Errorf("missing %s", ref)
	}
	return record, nil
}

func (s *memoryStore) Create(kind string, fields values.Map) (values.Record, error) {
	s.rev++
	fields = maps.Clone(fields)
	id := values.Args(fields).String("id", fmt.Sprint(s.rev))
	fields["id"] = id
	ref := values.Ref{Kind: kind, ID: id}
	if _, exists := s.records[ref]; exists {
		return values.Record{}, fmt.Errorf("%s already exists", ref)
	}
	fields["archiveStatus"] = "active"
	record := values.NewRecord(ref, values.Schema{Kind: kind}, fields, s, s)
	s.records[ref] = record
	return record, nil
}

func (s *memoryStore) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	if ref.Kind == decks.SubmissionKind && fields[s.failedSubmissionField] != nil {
		s.failedSubmissionField = ""
		return values.SaveResult{}, errCheckpoint
	}
	old, err := s.Load(ref)
	if err != nil {
		return values.SaveResult{}, err
	}
	raw := old.Raw()
	maps.Copy(raw, fields)
	record := values.NewRecord(ref, old.Schema(), raw, s, s)
	s.records[ref] = record
	s.rev++
	return values.NewSaveResult(record, s.rev, slices.Collect(maps.Keys(fields))), nil
}

func (s *memoryStore) Query(spec values.QuerySpec) (values.RecordSet, error) {
	var records []values.Record
	for ref, record := range s.records {
		if ref.Kind == spec.Kind && record.Field("archiveStatus").DisplayText() != "archived" {
			records = append(records, record)
		}
	}
	set := values.NewRecordSet(records, s)
	for field, wanted := range spec.Where {
		set = set.Where(field, wanted)
	}
	return set, nil
}

func (s *memoryStore) Related(from values.Ref, kind string) ([]values.Record, error) {
	var records []values.Record
	for ref, record := range s.records {
		if ref.Kind == kind && record.Field("parent").DisplayText() == from.String() {
			records = append(records, record)
		}
	}
	return records, nil
}

func (s *memoryStore) Schema(kind string) (values.Schema, bool) {
	return values.Schema{Kind: kind}, true
}
func (s *memoryStore) Rev() int64 { return s.rev }

func (s *memoryStore) Relate(kind string, from, to values.Ref) (values.SaveResult, error) {
	return s.Patch(from, values.Map{kind: to})
}

func (s *memoryStore) Unrelate(kind string, from, _ values.Ref) (values.SaveResult, error) {
	return s.Patch(from, values.Map{kind: nil})
}

func (s *memoryStore) Archive(ref values.Ref) (values.SaveResult, error) {
	return s.Patch(ref, values.Map{"archiveStatus": "archived"})
}

func (s *memoryStore) Restore(ref values.Ref) (values.SaveResult, error) {
	return s.Patch(ref, values.Map{"archiveStatus": "active"})
}
