package serving_test

import (
	"encoding/json"
	"testing"

	"ofam.dev/matomeru/subsystems/decks"
	"ofam.dev/matomeru/subsystems/values"
)

func TestAuthoredPageSharesDeckDelivery(t *testing.T) {
	proto, pane, _ := newDeckHost(t)
	store := proto.Records()
	service := proto.Decks()
	task, err := store.Create("task", values.Map{"title": "Feature"})
	if err != nil {
		t.Fatal(err)
	}
	lane, err := store.Create("lane", values.Map{"title": "Review", "task": task.Ref()})
	if err != nil {
		t.Fatal(err)
	}
	page, err := store.Create("ui.page", values.Map{
		"title": "Choose design", "pane": pane, "task": task.Ref(), "lane": lane.Ref(),
		"root": `{
		  "kind":"vstack","children":[
		    {"kind":"card","id":"commands","title":"Command choices","props":{"summary":"Pick one."},"children":[
		      {"kind":"text","actions":[{"label":"Ship","key":"1","command":"feature.change","args":{"mode":"ship"}}]},
		      {"kind":"text","actions":[{"label":"Rework","key":"2","command":"feature.change","args":{"mode":"revise"}}]}
		    ]},
		    {"kind":"card","id":"question","title":"Multiple choice","children":[
		      {"kind":"form","props":{"fields":[{"name":"choice","enum":["first","second"]},{"name":"notes"}],"onSubmit":"ui.answer"}}
		    ]}
		  ]
		}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	deck, err := service.OpenPage(page.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if deck.Title() != page.Title() || deck.OriginPane() != pane || deck.Task() != task.Ref() || deck.Lane() != lane.Ref() {
		t.Fatalf("authored deck lineage: %s, %s, %s, %s", deck.Title(), deck.OriginPane(), deck.Task(), deck.Lane())
	}
	cards := deck.Entries()
	if len(cards) != 2 || cards[0].Description() != "Pick one." || cards[1].Actions()[1].ID != "second" {
		t.Fatalf("authored cards: %#v", cards)
	}
	selected := cards[0].Actions()[1]
	if selected.Label != "Rework" {
		t.Fatalf("selected action = %#v", selected)
	}
	if _, err := deck.Decide(cards[0].ID(), selected.ID); err != nil {
		t.Fatal(err)
	}
	reopened, err := service.OpenPage(page.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Ref() != deck.Ref() || reopened.DecidedCount() != 1 {
		record, loadErr := store.Load(deck.Ref())
		set, queryErr := store.Query(values.QuerySpec{Kind: decks.DeckKind, Where: values.Map{"sourcePage": page.Ref()}})
		t.Fatalf("reopened %s (%d decided), want %s; original source = %#v (%v), related = %d, where = %d (%v)", reopened.Ref(), reopened.DecidedCount(), deck.Ref(), record.Field("sourcePage"), loadErr, page.Related(decks.DeckKind).Len(), set.Len(), queryErr)
	}
	batch, err := reopened.Submit(decks.SubmitTarget{})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Target() != pane || batch.Count() != 1 || batch.Document().Kind != "document" {
		t.Fatalf("submission target = %s, count = %d, document = %s", batch.Target(), batch.Count(), batch.Document())
	}
	inbox, err := proto.Messaging().Inbox(pane.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	message, ok := inbox.First()
	if !ok || inbox.Len() != 1 || message.Ref() != batch.Message() {
		t.Fatalf("origin inbox = %v, want one mail at %s", inbox.Items(), batch.Message())
	}
	doc, err := store.Load(batch.Document())
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Entries []decks.EntrySpec `json:"entries"`
	}
	if err := json.Unmarshal([]byte(doc.Field("payload").DisplayText()), &payload); err != nil {
		t.Fatal(err)
	}
	entry := payload.Entries[0]
	actions := entry.Meta["sourceActions"].(values.Map)
	action := actions[entry.Decision].(values.Map)
	node := entry.Meta["sourceNode"].(values.Map)
	if node["id"] != "commands" || action["command"] != "feature.change" || action["args"].(values.Map)["mode"] != "revise" {
		t.Fatalf("dossier lost the selected authored action: %#v", entry)
	}
	linked := page.Related(decks.DeckKind).Items()
	if len(linked) != 1 || linked[0].Ref() != deck.Ref() {
		t.Fatalf("source page related decks = %v", linked)
	}
	if ref, ok := linked[0].Field("sourcePage").AsRef(); !ok || ref != page.Ref() {
		t.Fatalf("deck source page = %s, want %s", ref, page.Ref())
	}
}
