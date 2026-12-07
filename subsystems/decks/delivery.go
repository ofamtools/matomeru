package decks

import (
	"errors"
	"fmt"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

func (e *engine) submit(ref values.Ref, target SubmitTarget) (Submission, error) {
	submission, err := e.deliver(ref, target)
	if err == nil {
		e.emit("deck.submitted", ref, values.Map{
			"submission": submission.Ref(), "document": submission.Document(),
			"message": submission.Message(), "pane": submission.Target(),
			"count": submission.Count(),
		})
	}
	return submission, err
}

// deliver serializes submissions and resumes any uncompleted delivery from its
// persisted snapshot before creating another batch.
func (e *engine) deliver(ref values.Ref, target SubmitTarget) (Submission, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	deck, err := e.load(ref)
	if err != nil {
		return Submission{}, err
	}
	target, err = e.normalizeTarget(deck, target)
	if err != nil {
		return Submission{}, err
	}
	if e.mail == nil {
		return Submission{}, errors.New("deck submission needs a messaging service")
	}
	draft, err := e.submissionDraft(deck, target)
	if err != nil {
		return Submission{}, err
	}
	draft, err = e.ensureDocument(draft)
	if err != nil {
		return Submission{}, err
	}
	draft, err = e.ensureTarget(draft, target)
	if err != nil {
		return Submission{}, err
	}
	draft, err = e.ensureMessage(draft)
	if err != nil {
		return Submission{}, err
	}
	return e.completeSubmission(draft)
}

func (e *engine) normalizeTarget(deck Deck, target SubmitTarget) (SubmitTarget, error) {
	if target.Mode == "" {
		target.Mode = TargetOriginal
	}
	switch target.Mode {
	case TargetOriginal:
		target.Pane = deck.OriginPane()
	case TargetPane:
		if target.Pane.IsZero() {
			target.Pane = deck.OriginPane()
		}
	case TargetNewAgent:
		if e.spawner == nil || strings.TrimSpace(target.Harness) == "" {
			return SubmitTarget{}, fmt.Errorf("%w: spawning needs a spawner and harness", ErrInvalid)
		}
		target.Pane = values.Ref{}
	default:
		return SubmitTarget{}, fmt.Errorf("%w: unknown submission target %q", ErrInvalid, target.Mode)
	}
	if target.Mode != TargetNewAgent && !paneRef(target.Pane) {
		return SubmitTarget{}, fmt.Errorf("%w: a target pane is required", ErrInvalid)
	}
	return target, nil
}

func (e *engine) submissionDraft(deck Deck, target SubmitTarget) (Submission, error) {
	records, err := e.children(deck.Ref(), SubmissionKind)
	if err != nil {
		return Submission{}, err
	}
	for _, record := range records {
		complete, _ := record.Field("completed").AsBool()
		if complete {
			continue
		}
		if !sameTarget(record, target) {
			return Submission{}, fmt.Errorf("%w: submission %s is already in progress for its selected target", ErrInvalid, record.Ref())
		}
		return Submission{record: record}, nil
	}
	batch := NewBatch(deck)
	if batch.Empty() {
		return Submission{}, ErrEmptyBatch
	}
	payload, err := batch.PayloadJSON()
	if err != nil {
		return Submission{}, err
	}
	fields := values.Map{
		"title": deck.Title() + " · review submission", DeckKind: deck.Ref(), "parent": deck.Ref(),
		"body": batch.SummaryMarkdown(), "payload": string(payload), "count": batch.Count(),
		"targetMode": target.Mode, "harness": target.Harness, "cwd": target.Cwd, "note": target.Note,
		"completed": false,
	}
	putRef(fields, "targetPane", target.Pane)
	setLineage(fields, deck)
	record, err := e.creator.Create(SubmissionKind, fields)
	return Submission{record: record}, err
}

func sameTarget(record values.Record, target SubmitTarget) bool {
	return record.Field("targetMode").DisplayText() == target.Mode &&
		(target.Mode == TargetNewAgent || fieldRef(record, "targetPane") == target.Pane) &&
		record.Field("harness").DisplayText() == target.Harness &&
		record.Field("cwd").DisplayText() == target.Cwd &&
		record.Field("note").DisplayText() == target.Note
}

func setLineage(fields values.Map, deck Deck) {
	putRef(fields, "task", deck.Task())
	putRef(fields, "lane", deck.Lane())
	putRef(fields, "pane", deck.OriginPane())
}

func (e *engine) ensureDocument(submission Submission) (Submission, error) {
	if !submission.Document().IsZero() {
		return submission, nil
	}
	// An interrupted write can find the same dossier even if the reference
	// was not yet recorded on the submission.
	docRef := values.Ref{Kind: "document", ID: "review-" + submission.Ref().ID}
	doc, err := e.reader.Load(docRef)
	if err != nil || doc.Ref().IsZero() {
		fields := values.Map{
			"id": docRef.ID, "title": submission.record.Title(), "parent": submission.Ref(),
			SubmissionKind: submission.Ref(), DeckKind: fieldRef(submission.record, DeckKind),
			"body":    submission.record.Field("body").DisplayText(),
			"payload": submission.record.Field("payload").DisplayText(),
		}
		for _, name := range []string{"task", "lane", "pane"} {
			putRef(fields, name, fieldRef(submission.record, name))
		}
		doc, err = e.creator.Create("document", fields)
		if err != nil {
			return Submission{}, err
		}
	}
	if fieldRef(doc, SubmissionKind) != submission.Ref() {
		return Submission{}, fmt.Errorf("dossier %s belongs to another submission", doc.Ref())
	}
	return e.patchSubmission(submission, values.Map{"document": doc.Ref()})
}

func (e *engine) ensureTarget(submission Submission, target SubmitTarget) (Submission, error) {
	if !submission.Target().IsZero() {
		return submission, nil
	}
	pane, err := e.spawner.Spawn(submission.Ref(), target)
	if err != nil {
		return Submission{}, err
	}
	if !paneRef(pane) {
		return Submission{}, fmt.Errorf("spawn returned invalid pane %s", pane)
	}
	return e.patchSubmission(submission, values.Map{"targetPane": pane})
}

func (e *engine) ensureMessage(submission Submission) (Submission, error) {
	if !submission.Message().IsZero() {
		return submission, nil
	}
	body := fmt.Sprintf("%s\n\nDeck: %s\nSubmission: %s\nDossier: %s",
		submission.record.Title(), fieldRef(submission.record, DeckKind), submission.Ref(), submission.Document())
	if note := submission.record.Field("note").DisplayText(); note != "" {
		body += "\n\n" + note
	}
	inbox, err := e.mail.Inbox(submission.Target().ID, false)
	if err != nil {
		return Submission{}, err
	}
	from := fieldRef(submission.record, "pane")
	lane := fieldRef(submission.record, "lane")
	for _, message := range inbox.Items() {
		if message.Field("body").DisplayText() == body &&
			message.Field("msgKind").DisplayText() == "request" &&
			fieldRef(message, "fromPane") == from && fieldRef(message, "lane") == lane {
			return e.patchSubmission(submission, values.Map{"message": message.Ref()})
		}
	}
	message, err := e.mail.Send(from.ID, submission.Target().ID, "request", body, lane)
	if err != nil {
		return Submission{}, err
	}
	return e.patchSubmission(submission, values.Map{"message": message.Ref()})
}

func (e *engine) completeSubmission(submission Submission) (Submission, error) {
	var payload submissionPayload
	if err := readJSON(submission.record, "payload", &payload); err != nil {
		return Submission{}, err
	}
	if _, err := e.writer.Relate("document", submission.Message(), submission.Document()); err != nil {
		return Submission{}, err
	}
	for _, sent := range payload.Entries {
		if _, err := e.writer.Patch(sent.Ref, values.Map{"submission": submission.Ref()}); err != nil {
			return Submission{}, err
		}
	}
	return e.patchSubmission(submission, values.Map{"completed": true})
}

func (e *engine) patchSubmission(s Submission, fields values.Map) (Submission, error) {
	result, err := e.writer.Patch(s.Ref(), fields)
	return Submission{record: result.Record()}, err
}

func paneRef(ref values.Ref) bool { return ref.Kind == "pane" && strings.TrimSpace(ref.ID) != "" }
