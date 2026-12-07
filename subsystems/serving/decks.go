package serving

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"ofam.dev/matomeru/subsystems/decks"
	"ofam.dev/matomeru/subsystems/values"
)

// DeckHandler mounts the deck pages and API alongside the ordinary catalog
// JSON-RPC handler. The deck service is shared with the host's DeckSteps.
func (s *Serving) DeckHandler(service *decks.Decks) http.Handler {
	return deckHandler(service, s.engine.mcpHandler())
}

func deckHandler(service *decks.Decks, rpc http.Handler) http.Handler {
	h := deckHTTP{service: service}
	routes := http.NewServeMux()
	routes.HandleFunc("GET /deck/{id}", h.show)
	routes.HandleFunc("GET /api/deck/{id}", h.get)
	routes.HandleFunc("PATCH /api/deck/{id}/entries/{entry}", h.patch)
	routes.HandleFunc("POST /api/deck/{id}/entries", h.add)
	routes.HandleFunc("POST /api/deck/{id}/submit", h.submit)

	mux := http.NewServeMux()
	mux.Handle("/deck/", routes)
	mux.Handle("/api/deck/", routes)
	mux.Handle("/", rpc)
	return mux
}

type deckHTTP struct {
	service *decks.Decks
}

func (h deckHTTP) show(w http.ResponseWriter, r *http.Request) {
	deck, err := h.open(r)
	if err != nil {
		writeDeckError(w, err)
		return
	}
	page, err := deck.ToHTML()
	if err != nil {
		writeDeckError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, page)
}

func (h deckHTTP) get(w http.ResponseWriter, r *http.Request) {
	deck, err := h.open(r)
	if err != nil {
		writeDeckError(w, err)
		return
	}
	query := r.URL.Query()
	view := decks.Search(deck, query.Get("q"))
	if query.Has("group") {
		view = view.InGroup(query.Get("group"))
	}
	writeDeckJSON(w, http.StatusOK, deckSnapshot(deck, view, ""))
}

func (h deckHTTP) patch(w http.ResponseWriter, r *http.Request) {
	var patch decks.EntryPatch
	if !readDeckJSON(w, r, &patch) {
		return
	}
	deck, err := h.open(r)
	if err != nil {
		writeDeckError(w, err)
		return
	}
	_, entry, err := deck.UpdateEntry(r.PathValue("entry"), patch)
	if err != nil {
		writeDeckError(w, err)
		return
	}
	writeDeckJSON(w, http.StatusOK, deckEntryJSON(entry))
}

func (h deckHTTP) add(w http.ResponseWriter, r *http.Request) {
	var spec decks.EntrySpec
	if !readDeckJSON(w, r, &spec) {
		return
	}
	deck, err := h.open(r)
	if err != nil {
		writeDeckError(w, err)
		return
	}
	_, entry, err := deck.AddEntry(spec)
	if err != nil {
		writeDeckError(w, err)
		return
	}
	writeDeckJSON(w, http.StatusCreated, deckEntryJSON(entry))
}

func (h deckHTTP) submit(w http.ResponseWriter, r *http.Request) {
	var target decks.SubmitTarget
	if !readDeckJSON(w, r, &target) {
		return
	}
	submission, err := h.service.Submit(deckRef(r.PathValue("id")), target)
	if err != nil {
		writeDeckError(w, err)
		return
	}
	writeDeckJSON(w, http.StatusCreated, deckSubmissionJSON(submission))
}

func (h deckHTTP) open(r *http.Request) (decks.Deck, error) {
	return h.service.Open(deckRef(r.PathValue("id")))
}

func readDeckJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media != "application/json" {
		writeDeckJSON(w, http.StatusUnsupportedMediaType, values.Map{"error": "Expected application/json"})
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	var body json.RawMessage
	if err := decoder.Decode(&body); err != nil {
		writeDeckError(w, fmt.Errorf("%w: %w", decks.ErrInvalid, err))
		return false
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		writeDeckError(w, fmt.Errorf("%w: expected a single JSON object", decks.ErrInvalid))
		return false
	}
	if body[0] != '{' {
		writeDeckError(w, fmt.Errorf("%w: expected a JSON object", decks.ErrInvalid))
		return false
	}
	fields := json.NewDecoder(bytes.NewReader(body))
	fields.DisallowUnknownFields()
	if err := fields.Decode(dst); err != nil {
		writeDeckError(w, fmt.Errorf("%w: %w", decks.ErrInvalid, err))
		return false
	}
	return true
}

func writeDeckJSON(w http.ResponseWriter, status int, value values.Map) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeDeckError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, decks.ErrDeckNotFound), errors.Is(err, decks.ErrEntryNotFound):
		status = http.StatusNotFound
	case errors.Is(err, decks.ErrEmptyBatch):
		status = http.StatusConflict
	case errors.As(err, &tooLarge):
		status = http.StatusRequestEntityTooLarge
	case errors.Is(err, decks.ErrInvalid):
		status = http.StatusBadRequest
	}
	writeDeckJSON(w, status, values.Map{"error": err.Error()})
}

func deckRef(id string) values.Ref { return values.Ref{Kind: decks.DeckKind, ID: id} }

func deckURL(deck decks.Deck, baseURL string) string {
	link := deck.WebURL()
	if link == "" {
		link = "/deck/" + url.PathEscape(deck.Ref().ID)
	}
	if baseURL != "" && strings.HasPrefix(link, "/") {
		link = strings.TrimRight(baseURL, "/") + link
	}
	return link
}

func deckSnapshot(deck decks.Deck, view decks.DeckView, baseURL string) values.Map {
	groups := view.Groups()
	groupJSON := make([]values.Map, 0, len(groups))
	for _, group := range groups {
		groupJSON = append(groupJSON, values.Map{
			"key": group.Key(), "label": group.Label(), "description": group.Description(),
			"order": group.Order(), "entries": deckEntriesJSON(group.Entries()),
			"totalCount": group.TotalCount(), "decidedCount": group.DecidedCount(),
			"undecidedCount": group.UndecidedCount(), "isComplete": group.IsComplete(),
		})
	}
	return values.Map{
		"id": deck.Ref().ID, "ref": deck.Ref(), "title": deck.Title(), "description": deck.Description(),
		"task": deck.Task(), "lane": deck.Lane(), "originPane": deck.OriginPane(), "webUrl": deckURL(deck, baseURL),
		"groups": groupJSON, "entries": deckEntriesJSON(view.Entries()), "defaultActions": deck.DefaultActions(),
		"totalCount": len(deck.Entries()), "decidedCount": deck.DecidedCount(), "undecidedCount": deck.UndecidedCount(),
		"pendingCount": deck.PendingCount(), "ownerAddedCount": deck.OwnerAddedCount(),
	}
}

func deckEntriesJSON(entries []decks.DeckEntry) []values.Map {
	out := make([]values.Map, 0, len(entries))
	for _, entry := range entries {
		out = append(out, deckEntryJSON(entry))
	}
	return out
}

func deckEntryJSON(entry decks.DeckEntry) values.Map {
	decision, _ := entry.Decision()
	return values.Map{
		"id": entry.ID(), "ref": entry.Ref(), "groupKey": entry.GroupKey(), "title": entry.Title(),
		"subtitle": entry.Subtitle(), "description": entry.Description(), "meta": entry.Meta(),
		"actions": entry.Actions(), "decision": decision.ID, "notes": entry.Notes(),
		"isDecided": entry.IsDecided(), "addedByOwner": entry.IsOwnerAdded(),
		"isPendingSubmit": entry.IsPendingSubmit(), "isSubmitted": entry.IsSubmitted(),
	}
}

func deckSubmissionJSON(s decks.Submission) values.Map {
	return values.Map{"ref": s.Ref(), "document": s.Document(), "message": s.Message(), "target": s.Target(), "count": s.Count()}
}

// DeckSteps supplies the atomic operations named in the review-deck noun
// bundle. The host adds these to its ordinary action engine before wiring
// Serving. baseURL is the web listener's public origin for returned links.
func DeckSteps(service *decks.Decks, baseURL ...string) map[string]func(values.RunState, values.Args) values.RunState {
	steps := deckSteps{service: service}
	if len(baseURL) != 0 {
		steps.baseURL = baseURL[0]
	}
	return map[string]func(values.RunState, values.Args) values.RunState{
		"decks.create": steps.create, "decks.get": steps.get, "decks.decide": steps.decide,
		"decks.add_entry": steps.add, "decks.submit": steps.submit, "decks.openPage": steps.openPage,
	}
}

type deckSteps struct {
	service *decks.Decks
	baseURL string
}

func (s deckSteps) create(rs values.RunState, args values.Args) values.RunState {
	var spec decks.DeckSpec
	err := decodeDeckArgs(args, &spec, map[string]string{"task": "task", "lane": "lane", "originPane": "pane"})
	if err != nil {
		return rs.Fail(err)
	}
	deck, err := s.service.Create(spec)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", deckSnapshot(deck, decks.NewView(deck), s.baseURL))
}

func (s deckSteps) get(rs values.RunState, args values.Args) values.RunState {
	deck, err := s.open(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	view := decks.Search(deck, args.String("q", ""))
	if group, ok := args["group"].(string); ok {
		view = view.InGroup(group)
	}
	return rs.WithValue("webUrl", deckURL(deck, s.baseURL)).WithValue("", deckSnapshot(deck, view, s.baseURL))
}

func (s deckSteps) decide(rs values.RunState, args values.Args) values.RunState {
	deck, err := s.open(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	entryRef, err := deckArgRef(args, "entry", decks.EntryKind)
	if err != nil {
		return rs.Fail(err)
	}
	if entryRef.IsZero() {
		return rs.Fail(fmt.Errorf("%w: entry is required", decks.ErrInvalid))
	}
	entry, ok := deck.Entry(entryRef.ID)
	if !ok {
		return rs.Fail(fmt.Errorf("%w: %s", decks.ErrEntryNotFound, entryRef.ID))
	}
	var patch decks.EntryPatch
	if err := decodeDeckArgs(args, &patch, nil); err != nil {
		return rs.Fail(err)
	}
	if choice := args.Int("choice", 0); choice != 0 {
		actions := entry.Actions()
		if choice < 1 || choice > len(actions) {
			return rs.Fail(fmt.Errorf("%w: no action in position %d", decks.ErrInvalid, choice))
		}
		patch.Decision = &actions[choice-1].ID
	}
	_, entry, err = deck.UpdateEntry(entry.ID(), patch)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", deckEntryJSON(entry))
}

func (s deckSteps) add(rs values.RunState, args values.Args) values.RunState {
	deck, err := s.open(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	var spec decks.EntrySpec
	if err := decodeDeckArgs(args, &spec, nil); err != nil {
		return rs.Fail(err)
	}
	if _, supplied := args["groupKey"]; !supplied {
		if ref, ok := args.Ref("selectedEntry"); ok {
			if selected, found := deck.Entry(ref.ID); found {
				spec.GroupKey = selected.GroupKey()
			}
		}
		if groups := deck.Groups(); spec.GroupKey == "" && len(groups) > 0 {
			spec.GroupKey = groups[0].Key()
		}
	}
	_, entry, err := deck.AddEntry(spec)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("entryRef", entry.Ref()).WithValue("", deckEntryJSON(entry))
}

func (s deckSteps) submit(rs values.RunState, args values.Args) values.RunState {
	deck, err := s.open(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	var target decks.SubmitTarget
	if err := decodeDeckArgs(args, &target, map[string]string{"pane": "pane"}); err != nil {
		return rs.Fail(err)
	}
	submission, err := deck.Submit(target)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", deckSubmissionJSON(submission))
}

func (s deckSteps) openPage(rs values.RunState, args values.Args) values.RunState {
	ref, ok := args.Ref("page")
	if !ok {
		return rs.Fail(fmt.Errorf("%w: a page reference is required", decks.ErrInvalid))
	}
	deck, err := s.service.OpenPage(ref)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", deck.Ref())
}

func (s deckSteps) open(rs values.RunState, args values.Args) (decks.Deck, error) {
	ref, err := deckArgRef(args, "deck", decks.DeckKind)
	if err != nil {
		return decks.Deck{}, err
	}
	if ref.IsZero() {
		if active := rs.Screen().ActiveRoute().Ref; active != nil && active.Kind == decks.DeckKind {
			ref = *active
		} else if subject, ok := rs.Value("$subject"); ok {
			ref = deckSubjectRef(subject)
		}
	}
	return s.service.Open(ref)
}

func deckSubjectRef(subject any) values.Ref {
	record, ok := subject.(values.Record)
	if !ok {
		return values.Ref{}
	}
	if record.Kind() == decks.DeckKind {
		return record.Ref()
	}
	if record.Kind() == decks.EntryKind {
		ref, _ := record.Field(decks.DeckKind).AsRef()
		return ref
	}
	return values.Ref{}
}

func deckArgRef(args values.Args, key, kind string) (values.Ref, error) {
	if args[key] == nil {
		return values.Ref{}, nil
	}
	ref, ok := args.Ref(key)
	if raw, isID := args[key].(string); !ok && isID && strings.TrimSpace(raw) != "" && !strings.Contains(raw, ":") {
		ref, ok = values.Ref{Kind: kind, ID: strings.TrimSpace(raw)}, true
	}
	if !ok || ref.Kind != kind {
		return values.Ref{}, fmt.Errorf("%w: %s must be a %s reference", decks.ErrInvalid, key, kind)
	}
	return ref, nil
}

func decodeDeckArgs(args values.Args, target any, refs map[string]string) error {
	args = maps.Clone(args)
	for name, kind := range refs {
		ref, err := deckArgRef(args, name, kind)
		if err != nil {
			return err
		}
		if !ref.IsZero() {
			args[name] = ref
		}
	}
	payload, err := json.Marshal(args)
	if err != nil {
		return fmt.Errorf("%w: %w", decks.ErrInvalid, err)
	}
	if err := json.Unmarshal(payload, target); err != nil {
		return fmt.Errorf("%w: %w", decks.ErrInvalid, err)
	}
	return nil
}
