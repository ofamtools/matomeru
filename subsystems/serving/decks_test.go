package serving_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/decks"
	"ofam.dev/matomeru/subsystems/serving"
	"ofam.dev/matomeru/subsystems/values"
)

func TestDeckHTTPRoundTrip(t *testing.T) {
	proto, service, origin, spawner := newDeckHost(t)
	deck, err := service.Create(servingDeckSpec(origin))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(proto.Serving().DeckHandler(service))
	t.Cleanup(server.Close)
	api := "/api/deck/" + deck.Ref().ID

	page := deckHTTP(t, server, http.MethodGet, "/deck/"+deck.Ref().ID, "", "", http.StatusOK)
	for _, text := range []string{"Missing &lt;verbs&gt;", "Record Actions", "Toggle the pinned flag", "id=\"highlight\"", "+ Add custom item", "Submit Answered (0)"} {
		if !strings.Contains(string(page), text) {
			t.Errorf("HTML page missing %q", text)
		}
	}
	full := deckObject(t, deckHTTP(t, server, http.MethodGet, api, "", "", 200))
	assertDeckCounts(t, full, 3, 0)
	entries, _ := full["entries"].([]any)
	groups, _ := full["groups"].([]any)
	if len(entries) != 3 || len(groups) != 3 {
		t.Fatalf("unfiltered deck snapshot = %v", full)
	}
	restricted := deckObject(t, deckHTTP(t, server, http.MethodGet, api+"?group=files&q=diff", "", "", 200))
	assertDeckEntries(t, restricted, "files-diff")

	first := deckObject(t, deckHTTP(t, server, http.MethodPatch, api+"/entries/record-pin",
		"application/json; charset=utf-8", `{"decision":"port","notes":"Preserve the binding"}`, 200))
	if first["decision"] != "port" || first["notes"] != "Preserve the binding" || first["isPendingSubmit"] != true {
		t.Fatalf("first patch = %v", first)
	}
	deckHTTP(t, server, http.MethodPatch, api+"/entries/record-pin", "application/json", `{"decision":"missing","notes":"Discard this"}`, 400)

	added := deckObject(t, deckHTTP(t, server, http.MethodPost, api+"/entries",
		"application/json", `{"id":"custom","title":"Describe this","groupKey":"files"}`, 201))
	if added["id"] != "custom" || added["addedByOwner"] != true || added["isPendingSubmit"] != true {
		t.Fatalf("added entry = %v", added)
	}
	moved := deckObject(t, deckHTTP(t, server, http.MethodPatch, api+"/entries/custom",
		"application/json", `{"title":"Apply this too","groupKey":"pane","notes":"Include in first batch"}`, 200))
	if moved["groupKey"] != "pane" || moved["title"] != "Apply this too" {
		t.Fatalf("edited entry = %v", moved)
	}
	deckHTTP(t, server, http.MethodPost, api+"/submit", "text/plain", `{"mode":"original"}`, 415)
	batch := deckObject(t, deckHTTP(t, server, http.MethodPost, api+"/submit",
		"application/json", `{"mode":"original"}`, 201))
	assertDeckMail(t, proto, batch, origin, 2, "Preserve the binding", "Apply this too")
	assertDeckCounts(t, deckObject(t, deckHTTP(t, server, http.MethodGet, api, "", "", 200)), 4, 0)
	deckHTTP(t, server, http.MethodPost, api+"/submit", "application/json", `{"mode":"original"}`, 409)
	fresh, err := service.Open(deck.Ref())
	if err != nil {
		t.Fatal(err)
	}
	open, found := fresh.Entry("files-diff")
	if !found || open.IsSubmitted() || !open.IsUndecided() {
		t.Fatal("first batch did not preserve the unanswered files card")
	}
	for _, id := range []string{"record-pin", "custom"} {
		entry, found := fresh.Entry(id)
		if !found || !entry.IsSubmitted() {
			t.Errorf("first batch did not mark %q submitted", id)
		}
	}

	deckHTTP(t, server, http.MethodPatch, api+"/entries/files-diff",
		"application/json", `{"notes":"Use the existing preview"}`, 200)
	batch = deckObject(t, deckHTTP(t, server, http.MethodPost, api+"/submit",
		"application/json", `{"mode":"new_agent","harness":"codex-astra"}`, 201))
	assertDeckMail(t, proto, batch, spawner.target, 1, "Use the existing preview")
	select {
	case request := <-spawner.requests:
		submissionRef, _ := values.Args(batch).Ref("ref")
		if request.submission != submissionRef || request.target.Mode != "new_agent" || request.target.Harness != "codex-astra" {
			t.Fatalf("spawn target = %+v", request)
		}
	default:
		t.Fatal("no agent spawn was recorded")
	}

	route := values.Route{View: "review_deck", Ref: ptrDeckRef(deck.Ref())}
	tui, err := proto.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	regions := tui.Regions()
	if len(regions) != 2 || regions[0].ViewKey() != "table" || regions[1].Follows() != regions[0].ID() {
		t.Fatalf("deck page did not mount the shared table and detail regions: %v", regions)
	}
	frame, err := proto.Rendering().Paint(proto.UI().Project(proto.UI().Mount(tui)),
		values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}})
	if err != nil || !strings.Contains(frame.String(), "record.pin") {
		t.Fatalf("render configured deck page: %v\n%s", err, frame.String())
	}
}

func TestDeckMCPUsesTheServingCatalog(t *testing.T) {
	proto, service, origin, _ := newDeckHost(t)
	loadDeckVerbs(t, proto)
	actions := deckTestActions{Actions: proto.Actions(), steps: serving.DeckSteps(service, "http://127.0.0.1:64999")}
	runner := serving.New(proto.Catalog().Reader(), actions, proto.Records(), proto.Registry())
	server := httptest.NewServer(runner.DeckHandler(service))
	t.Cleanup(server.Close)

	listed := tools(t, server)
	for _, name := range []string{"decks.create", "decks.get", "decks.add_entry", "decks.decide", "decks.submit", "records.query"} {
		if _, ok := listed[name]; !ok {
			t.Errorf("catalog omitted %s", name)
		}
	}
	spec := servingDeckSpec(origin)
	created := invoke(t, server, "decks.create", values.Map{
		"title": spec.Title, "groups": spec.Groups, "entries": spec.Entries,
		"defaultActions": spec.DefaultActions, "originPane": origin.ID,
	})["result"].(values.Map)
	ref, ok := values.Args(created).Ref("ref")
	if !ok || created["webUrl"] != "http://127.0.0.1:64999/deck/"+ref.ID {
		t.Fatalf("created deck = %v", created)
	}
	fetch := invoke(t, server, "decks.get", values.Map{"deck": ref.String(), "group": "files"})
	assertDeckEntries(t, fetch["result"].(values.Map), "files-diff")
	added := invoke(t, server, "decks.add_entry", values.Map{"deck": ref.ID, "title": "Extra issue", "groupKey": "record"})
	entry := added["result"].(values.Map)
	if entry["addedByOwner"] != true {
		t.Fatalf("MCP-created entry = %v", entry)
	}
	decided := invoke(t, server, "decks.decide", values.Map{
		"deck": ref, "entry": "record-pin", "decision": "port", "notes": "Decided through MCP",
	})["result"].(values.Map)
	if decided["decision"] != "port" {
		t.Fatalf("MCP decision = %v", decided)
	}
	cleared := invoke(t, server, "decks.decide", values.Map{
		"deck": ref, "entry": "record-pin", "decision": "",
	})["result"].(values.Map)
	if cleared["decision"] != "" || cleared["notes"] != "Decided through MCP" {
		t.Fatalf("MCP clearing did not preserve notes: %v", cleared)
	}
	batch := invoke(t, server, "decks.submit", values.Map{"deck": ref, "mode": "original"})["result"].(values.Map)
	assertDeckMail(t, proto, batch, origin, 2, "Decided through MCP", "Extra issue")
}

func newDeckHost(t *testing.T) (*subsystems.Prototype, *decks.Decks, values.Ref, *deckTestSpawner) {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "decks.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := subsystems.NewPrototype(store, nil)
	origin, err := proto.Records().Create("pane", values.Map{"title": "Original agent"})
	if err != nil {
		t.Fatal(err)
	}
	newAgent, err := proto.Records().Create("pane", values.Map{"title": "New agent"})
	if err != nil {
		t.Fatal(err)
	}
	spawner := &deckTestSpawner{target: newAgent.Ref(), requests: make(chan deckSpawnRequest, 2)}
	reader := proto.Records().Reader()
	service := decks.New(reader, reader.(values.RecordWriter), proto.Records().Creator(), proto.Messaging(), nil, spawner)
	return proto, service, origin.Ref(), spawner
}

func servingDeckSpec(origin values.Ref) decks.DeckSpec {
	return decks.DeckSpec{
		Title: "Missing <verbs>", OriginPane: origin,
		DefaultActions: []decks.ActionChoice{{ID: "port", Label: "Port", Description: "Port the action", Tone: "success"}},
		Groups: []decks.GroupSpec{
			{Key: "record", Label: "Record Actions"}, {Key: "files", Label: "Files"}, {Key: "pane", Label: "Pane"},
		},
		Entries: []decks.EntrySpec{
			{ID: "record-pin", GroupKey: "record", Title: "record.pin", Description: "Toggle the pinned flag"},
			{ID: "files-diff", GroupKey: "files", Title: "files.diff", Description: "Open a diff for the file"},
			{ID: "pane-list", GroupKey: "pane", Title: "pane.list"},
		},
	}
}

func ptrDeckRef(ref values.Ref) *values.Ref { return &ref }

type deckTestSpawner struct {
	target   values.Ref
	requests chan deckSpawnRequest
}

type deckSpawnRequest struct {
	submission values.Ref
	target     decks.SubmitTarget
}

func (s deckTestSpawner) Spawn(submission values.Ref, target decks.SubmitTarget) (values.Ref, error) {
	s.requests <- deckSpawnRequest{submission: submission, target: target}
	return s.target, nil
}

// deckTestActions installs the transport's atomic steps in the fixture. The
// prototype constructor's fixed action map is owned by its separate lane.
type deckTestActions struct {
	serving.Actions
	steps map[string]func(values.RunState, values.Args) values.RunState
}

func (a deckTestActions) Execute(eval values.Evaluation) values.ActionRun {
	cmd, ready := eval.Command()
	if step, ok := a.steps[cmd.Verb]; ready && ok {
		return values.NewActionRun(step(values.NewRunState(eval.Screen(), nil), cmd.Args), true, nil)
	}
	return a.Actions.Execute(eval)
}

func loadDeckVerbs(t *testing.T, proto *subsystems.Prototype) {
	t.Helper()
	bundle, err := os.ReadFile("../config/nouns/review_deck.json")
	if err != nil {
		t.Fatal(err)
	}
	var noun struct {
		Kind  string       `json:"kind"`
		Verbs []values.Map `json:"verbs"`
	}
	if err := json.Unmarshal(bundle, &noun); err != nil {
		t.Fatal(err)
	}
	for _, verb := range noun.Verbs {
		if verb["id"] == nil {
			verb["id"] = noun.Kind + "." + values.Args(verb).String("method", "")
		}
		if _, err := proto.Config().Create("verb", verb); err != nil {
			t.Fatal(err)
		}
	}
}

func deckHTTP(t *testing.T, server *httptest.Server, method, path, media, body string, status int) []byte {
	t.Helper()
	req, err := http.NewRequest(method, server.URL+path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", media)
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	payload, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status {
		t.Fatalf("%s %s: got %d, want %d: %s", method, path, res.StatusCode, status, payload)
	}
	return payload
}

func deckObject(t *testing.T, body []byte) values.Map {
	t.Helper()
	var result values.Map
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("decode deck object: %v (%s)", err, body)
	}
	return result
}

func assertDeckCounts(t *testing.T, deck values.Map, total, pending int) {
	t.Helper()
	fields := values.Args(deck)
	if fields.Int("totalCount", -1) != total || fields.Int("pendingCount", -1) != pending {
		t.Fatalf("deck counts: got %v total, %v pending, want %d/%d", deck["totalCount"], deck["pendingCount"], total, pending)
	}
}

func assertDeckEntries(t *testing.T, deck values.Map, id string) {
	t.Helper()
	entries, ok := deck["entries"].([]any)
	if !ok || len(entries) != 1 || entries[0].(values.Map)["id"] != id {
		t.Fatalf("expected only entry %q, got %v", id, deck["entries"])
	}
}

func assertDeckMail(t *testing.T, proto *subsystems.Prototype, batch values.Map, recipient values.Ref, count int, content ...string) {
	t.Helper()
	fields := values.Args(batch)
	docRef, hasDoc := fields.Ref("document")
	msgRef, hasMsg := fields.Ref("message")
	if !hasDoc || !hasMsg || fields.Int("count", -1) != count {
		t.Fatalf("submission response = %v", batch)
	}
	document, err := proto.Records().Load(docRef)
	if err != nil {
		t.Fatal(err)
	}
	for _, snippet := range content {
		if !strings.Contains(document.Field("body").DisplayText(), snippet) {
			t.Errorf("summary missing %q: %v", snippet, document.Raw())
		}
	}
	inbox, err := proto.Messaging().Inbox(recipient.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	msg, found := inbox.First()
	if !found || inbox.Len() != 1 || msg.Ref() != msgRef || msg.Field("msgKind").DisplayText() != "request" ||
		!strings.Contains(msg.Field("body").DisplayText(), docRef.String()) {
		t.Fatalf("recipient %s did not get the batch mail: %v", recipient, inbox.Items())
	}
}
