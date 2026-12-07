package subsystems_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/decks"
	"ofam.dev/matomeru/subsystems/values"
)

func pickPrototypePage(t *testing.T, proto *subsystems.Prototype, screen values.Screen, id string) values.Screen {
	t.Helper()
	picker := listKeys(t, proto, screen, "g", "p", "/")
	picker = prototypeKey(t, proto, picker, "paste", "page:"+id)
	selected, ok := collectionRegion(t, picker).Nav().Selected()
	if !ok || selected.Ref() != (values.Ref{Kind: "page", ID: id}) {
		t.Fatalf("page picker did not find %s: %s", id, picker.FormatSummary())
	}
	page := listKeys(t, proto, picker, "enter")
	if page.ActiveRoute().View != id || page.Top().Z() != 0 {
		t.Fatalf("page picker did not open %s: %s", id, page.FormatSummary())
	}
	return page
}

func loadPrototypeRecord(t *testing.T, proto *subsystems.Prototype, ref values.Ref) values.Record {
	t.Helper()
	rec, err := proto.Records().Load(ref)
	if err != nil {
		t.Fatalf("load %s: %v", ref, err)
	}
	return rec
}

func TestOutlinePageFoldsFocusesAndReorders(t *testing.T) {
	store, proto := openPrototypeStore(t)
	recs := proto.Records()
	root := mustCreate(t, recs, "task", values.Map{"title": "Root", "order": 1})
	first := mustCreate(t, recs, "task", values.Map{"title": "First child", "parent": root.Ref(), "order": 1})
	second := mustCreate(t, recs, "task", values.Map{"title": "Second child", "parent": root.Ref(), "order": 2})
	mustCreate(t, recs, "task", values.Map{"title": "Grandchild", "parent": second.Ref(), "order": 1})
	mustCreate(t, recs, "task", values.Map{"title": "Other root", "order": 2})

	screen := pickPrototypePage(t, proto, mountPickerOrigin(t, proto), "outline")
	if got := collectionRegion(t, screen).ViewKey(); got != "tree" {
		t.Fatalf("Outline uses %q, want tree", got)
	}
	full := []string{"Root", "First child", "Second child", "Grandchild", "Other root"}
	assertTitles(t, collectionRegion(t, screen).Nav(), full...)
	for _, step := range []struct {
		key  string
		want []string
	}{
		{"a", []string{"Root", "Other root"}},
		{"o", full},
		{"c", []string{"Root", "Other root"}},
		{"R", full},
		{"M", []string{"Root", "Other root"}},
		{"o", []string{"Root", "First child", "Second child", "Other root"}},
		{"R", full},
	} {
		screen = listKeys(t, proto, screen, "z", step.key)
		assertTitles(t, collectionRegion(t, screen).Nav(), step.want...)
	}

	screen = listKeys(t, proto, screen, "g", "g", "j", "j", "z", "f")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Second child", "Grandchild")
	screen = listKeys(t, proto, screen, "z", "F")
	assertTitles(t, collectionRegion(t, screen).Nav(), full...)

	screen = listKeys(t, proto, screen, "g", "g", "j", "j")
	before, err := store.LatestChangeSetNumber()
	if err != nil {
		t.Fatal(err)
	}
	screen = listKeys(t, proto, screen, "K")
	assertTitles(t, collectionRegion(t, screen).Nav(), "Root", "Second child", "Grandchild", "First child", "Other root")
	assertSelection(t, collectionRegion(t, screen).Nav(), "Second child")
	after, err := store.LatestChangeSetNumber()
	if err != nil || after != before+1 {
		t.Fatalf("one move must create one change set, got %d to %d, error %v", before, after, err)
	}
	assertOutlinePlacement(t, proto, second.Ref(), root.Ref(), "1")
	assertOutlinePlacement(t, proto, first.Ref(), root.Ref(), "2")

	screen = listKeys(t, proto, screen, "J")
	assertTitles(t, collectionRegion(t, screen).Nav(), full...)
	assertOutlinePlacement(t, proto, second.Ref(), root.Ref(), "2")
	screen = listKeys(t, proto, screen, ">")
	assertOutlinePlacement(t, proto, second.Ref(), first.Ref(), "1")
	assertSelection(t, collectionRegion(t, screen).Nav(), "Second child")
	screen = listKeys(t, proto, screen, "<")
	assertOutlinePlacement(t, proto, second.Ref(), root.Ref(), "2")
	assertTitles(t, collectionRegion(t, screen).Nav(), full...)
}

func assertOutlinePlacement(t *testing.T, proto *subsystems.Prototype, ref, wantParent values.Ref, wantOrder string) {
	t.Helper()
	rec := loadPrototypeRecord(t, proto, ref)
	parent, _ := rec.Field("parent").AsRef()
	order := rec.Field("order").DisplayText()
	if parent != wantParent || order != wantOrder {
		t.Fatalf("%s saved parent %s and order %s, want %s and %s", ref, parent, order, wantParent, wantOrder)
	}
}

func TestWorkPageCyclesTemplatesAndFollowsLiveExtras(t *testing.T) {
	_, proto := openPrototypeStore(t)
	recs := proto.Records()
	project := mustCreate(t, recs, "project", values.Map{"title": "Project North"})
	first := mustCreate(t, recs, "task", values.Map{"title": "First active task", "workStatus": "active", "order": 1, "project": project.Ref()})
	second := mustCreate(t, recs, "task", values.Map{"title": "Second active task", "workStatus": "active", "order": 2})
	mustCreate(t, recs, "task", values.Map{"title": "Finished task", "workStatus": "done", "order": 3})
	lane := mustCreate(t, recs, "lane", values.Map{"title": "Project review lane", "project": project.Ref()})
	pane := mustCreate(t, recs, "pane", values.Map{"title": "Active task pane", "task": first.Ref()})
	doc := mustCreate(t, recs, "document", values.Map{"title": "Linked working notes"})
	if _, err := first.Relate("plan", doc.Ref()); err != nil {
		t.Fatal(err)
	}

	screen := pickPrototypePage(t, proto, mountPickerOrigin(t, proto), "work")
	assertTitles(t, collectionRegion(t, screen).Nav(), first.Title(), second.Title())
	firstExtras := []string{lane.Title(), pane.Title(), doc.Title()}
	assertPrototypeFrameText(t, proto, screen, firstExtras, nil)
	for i, template := range []string{"tree", "table", "cards", "rich"} {
		if i > 0 {
			screen = listKeys(t, proto, screen, "g", "v")
		}
		region := collectionRegion(t, screen)
		if got := region.ViewKey(); got != template {
			t.Fatalf("template %d = %q, want %q", i, got, template)
		}
		assertSelection(t, region.Nav(), first.Title())
	}

	// Write a relation after opening Work; moving the cursor should read it.
	live := mustCreate(t, recs, "document", values.Map{"title": "Live second-task notes", "task": second.Ref()})
	screen = listKeys(t, proto, screen, "j")
	assertSelection(t, collectionRegion(t, screen).Nav(), second.Title())
	assertPrototypeFrameText(t, proto, screen, []string{live.Title()}, firstExtras)
}

func assertPrototypeFrameText(t *testing.T, proto *subsystems.Prototype, screen values.Screen, present, absent []string) {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 172, Height: 44}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range present {
		if !strings.Contains(frame.String(), text) {
			t.Fatalf("frame missing %q:\n%s", text, frame.String())
		}
	}
	for _, text := range absent {
		if strings.Contains(frame.String(), text) {
			t.Fatalf("frame unexpectedly contains %q:\n%s", text, frame.String())
		}
	}
}

func TestCanvasReviewDeckSubmitsAnAnnotatedBatchInTUI(t *testing.T) {
	_, proto := openPrototypeStore(t)
	origin := mustCreate(t, proto.Records(), "pane", values.Map{"title": "Review origin"})
	deck, err := proto.Decks().Create(decks.DeckSpec{
		Title: "Canvas keyboard review", OriginPane: origin.Ref(),
		DefaultActions: []decks.ActionChoice{
			{ID: "approve", Label: "Approve"},
			{ID: "revise", Label: "Request revision"},
			{ID: "skip", Label: "Skip for now"},
		},
		Entries: []decks.EntrySpec{{ID: "original", Title: "Verify structured keys"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	screen := pickPrototypePage(t, proto, mountPickerOrigin(t, proto), "canvas")
	assertSelection(t, collectionRegion(t, screen).Nav(), deck.Title())
	screen = listKeys(t, proto, screen, "enter")
	route := screen.ActiveRoute()
	if route.View != "canvas" || route.Ref == nil || *route.Ref != deck.Ref() {
		t.Fatalf("opening Canvas did not select deck %s: %s", deck.Ref(), screen.FormatSummary())
	}
	assertSelection(t, collectionRegion(t, screen).Nav(), "Verify structured keys")
	assertPrototypeFrameText(t, proto, screen, []string{"Approve", "Request revision", "Skip for now"}, nil)

	screen = listKeys(t, proto, screen, "1")
	assertDeckDecision(t, proto, deck.Ref(), "approve")
	screen = listKeys(t, proto, screen, "2")
	assertDeckDecision(t, proto, deck.Ref(), "revise")
	screen = listKeys(t, proto, screen, "3")
	assertDeckDecision(t, proto, deck.Ref(), "skip")

	screen = listKeys(t, proto, screen, "tab", "g", "g", "j")
	assertSelection(t, collectionRegion(t, screen).Nav(), "Request revision")
	screen = listKeys(t, proto, screen, "enter")
	assertDeckDecision(t, proto, deck.Ref(), "revise")
	if rec, _ := collectionRegion(t, screen).Nav().Selected(); rec.Kind() != decks.EntryKind {
		screen = listKeys(t, proto, screen, "shift+tab")
	}

	const note = "Reuse the shared behavior"
	const custom = "Verify live refresh"
	screen = fillCanvasInput(t, proto, screen, "e", note)
	screen = fillCanvasInput(t, proto, screen, "+", custom)
	pending, err := proto.Decks().Open(deck.Ref())
	if err != nil {
		t.Fatal(err)
	}
	original, _ := pending.Entry("original")
	customIndex := slices.IndexFunc(pending.Entries(), func(entry decks.DeckEntry) bool { return entry.Title() == custom })
	if original.Notes() != note || pending.PendingCount() != 2 || customIndex < 0 || !pending.Entries()[customIndex].IsOwnerAdded() {
		t.Fatalf("pending cards = %d, original notes = %q, custom card index = %d", pending.PendingCount(), original.Notes(), customIndex)
	}

	listKeys(t, proto, screen, "S")
	submitted, err := proto.Decks().Open(deck.Ref())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range submitted.Entries() {
		if !entry.IsSubmitted() {
			t.Errorf("%q was not marked submitted", entry.Title())
		}
	}
	assertCanvasDelivery(t, proto, origin.Ref(), submitted.Ref(), note, custom)
}

func assertDeckDecision(t *testing.T, proto *subsystems.Prototype, ref values.Ref, want string) {
	t.Helper()
	deck, err := proto.Decks().Open(ref)
	if err != nil {
		t.Fatal(err)
	}
	original, found := deck.Entry("original")
	choice, chosen := original.Decision()
	if !found || !chosen || choice.ID != want {
		t.Fatalf("original card decision = %q, want %q", choice.ID, want)
	}
}

func fillCanvasInput(t *testing.T, proto *subsystems.Prototype, screen values.Screen, key, text string) values.Screen {
	t.Helper()
	screen = listKeys(t, proto, screen, key)
	if _, ok := collectionRegion(t, screen).Input(); !ok || screen.Top().Z() != 0 {
		t.Fatalf("%q did not start an inline input: %s", key, screen.FormatSummary())
	}
	screen = prototypeKey(t, proto, screen, "paste", text)
	return listKeys(t, proto, screen, "enter")
}

func assertCanvasDelivery(t *testing.T, proto *subsystems.Prototype, origin, deck values.Ref, note, custom string) {
	t.Helper()
	batches, err := proto.Records().Query(values.QuerySpec{Kind: decks.SubmissionKind})
	if err != nil || batches.Len() != 1 {
		t.Fatalf("expected one persisted submission, got %d, error %v", batches.Len(), err)
	}
	batch, _ := batches.First()
	docRef, _ := batch.Field("document").AsRef()
	messageRef, _ := batch.Field("message").AsRef()
	target, _ := batch.Field("targetPane").AsRef()
	if docRef.Kind != "document" || target != origin || batch.Field("count").DisplayText() != "2" {
		t.Fatalf("wrong submission target, count or dossier: %v", batch.Raw())
	}
	dossier := loadPrototypeRecord(t, proto, docRef)
	if source, _ := dossier.Field(decks.SubmissionKind).AsRef(); source != batch.Ref() {
		t.Fatalf("dossier points to %s, want %s", source, batch.Ref())
	}
	payload := readCanvasDelivery(t, dossier)
	if payload.Deck != deck || len(payload.Entries) != 2 || payload.Entries[0].Decision != "revise" ||
		payload.Entries[0].Notes != note || payload.Entries[1].Title != custom {
		t.Fatalf("dossier batch = %+v", payload)
	}
	inbox, err := proto.Messaging().Inbox(origin.ID, true)
	message, _ := inbox.First()
	if err != nil || inbox.Len() != 1 || message.Ref() != messageRef ||
		!strings.Contains(message.Field("body").DisplayText(), docRef.String()) {
		t.Fatalf("original pane did not receive dossier %s: %v, error %v", docRef, message.Raw(), err)
	}
}

func TestCanvasReviewsAnAuthoredPageInTUI(t *testing.T) {
	_, proto := openPrototypeStore(t)
	recs := proto.Records()
	task := mustCreate(t, recs, "task", values.Map{"title": "Author review request"})
	origin := mustCreate(t, recs, "pane", values.Map{"title": "Author", "task": task.Ref()})
	page := mustCreate(t, recs, "ui.page", values.Map{
		"title": "Authored action review", "pane": origin.Ref(), "task": task.Ref(),
		"root": values.Map{
			"kind": "vstack",
			"children": []any{values.Map{
				"kind": "card", "id": "release-choice", "title": "Release choice",
				"actions": []any{values.Map{
					"label": "Ship this change", "command": "feature.change",
					"args": values.Map{"mode": "ship"},
				}},
			}},
		},
	})

	screen := pickPrototypePage(t, proto, mountPickerOrigin(t, proto), "canvas")
	assertSelection(t, collectionRegion(t, screen).Nav(), page.Title())
	screen = listKeys(t, proto, screen, "enter")
	assertPrototypeFrameText(t, proto, screen, []string{"Release choice", "Ship this change"}, nil)
	screen = listKeys(t, proto, screen, "1")
	const note = "Keep the review context"
	screen = fillCanvasInput(t, proto, screen, "e", note)
	inbox, err := proto.Messaging().Inbox(origin.Ref().ID, true)
	if err != nil || inbox.Len() != 0 {
		t.Fatalf("author received mail before S: %v, error %v", inbox.Items(), err)
	}

	listKeys(t, proto, screen, "S")
	inbox, err = proto.Messaging().Inbox(origin.Ref().ID, true)
	if err != nil || inbox.Len() != 1 {
		t.Fatalf("author inbox has %d messages, want one, error %v", inbox.Len(), err)
	}
	message, _ := inbox.First()
	dossier, ok := message.Related("document").First()
	if !ok {
		t.Fatalf("author's submission mail has no linked dossier: %v", message.Raw())
	}
	payload := readCanvasDelivery(t, dossier)
	backing := loadPrototypeRecord(t, proto, payload.Deck)
	if source, _ := backing.Field("sourcePage").AsRef(); source != page.Ref() {
		t.Fatalf("submitted deck source = %s, want authored page %s", source, page.Ref())
	}
	if len(payload.Entries) != 1 {
		t.Fatalf("expected one authored answer, got %d", len(payload.Entries))
	}
	answer := payload.Entries[0]
	if answer.Title != "Release choice" || answer.Notes != note || answer.Decision != "feature.change" {
		t.Fatalf("persisted authored answer = %+v", answer)
	}
}

type canvasDelivery struct {
	Deck    values.Ref        `json:"deck"`
	Entries []decks.EntrySpec `json:"entries"`
}

func readCanvasDelivery(t *testing.T, dossier values.Record) canvasDelivery {
	t.Helper()
	var payload canvasDelivery
	if err := json.Unmarshal([]byte(dossier.Field("payload").DisplayText()), &payload); err != nil {
		t.Fatalf("decode dossier %s: %v", dossier.Ref(), err)
	}
	return payload
}
