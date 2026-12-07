package decks

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
)

// SubmissionBatch freezes the pending entries of one deck snapshot.
type SubmissionBatch struct {
	deck    Deck
	entries DeckEntries
}

func NewBatch(deck Deck) SubmissionBatch {
	entries := slices.DeleteFunc(deck.Entries(), func(entry DeckEntry) bool { return !entry.IsPendingSubmit() })
	return SubmissionBatch{deck: deck, entries: entries}
}

func Pending(deck Deck) DeckEntries { return NewBatch(deck).Pending() }
func Summary(deck Deck) string      { return NewBatch(deck).SummaryMarkdown() }

func (b SubmissionBatch) Pending() DeckEntries { return slices.Clone(b.entries) }
func (b SubmissionBatch) Empty() bool          { return b.Count() == 0 }
func (b SubmissionBatch) Count() int           { return len(b.entries) }

func (b SubmissionBatch) SummaryMarkdown() string {
	var body strings.Builder
	fmt.Fprintf(&body, "# %s\n\n%d submitted cards from %s.\n", markdownText(b.deck.Title()), b.Count(), b.deck.Ref())
	for _, group := range groupEntries(b.deck.groups, b.entries) {
		if group.TotalCount() == 0 {
			continue
		}
		fmt.Fprintf(&body, "\n## %s\n\n", markdownText(group.Label()))
		for _, entry := range group.Entries() {
			fmt.Fprintf(&body, "- **%s**", markdownText(entry.Title()))
			if decision, ok := entry.Decision(); ok {
				fmt.Fprintf(&body, " · %s", markdownText(decision.Label))
			}
			if entry.IsOwnerAdded() {
				body.WriteString(" · Owner-added")
			}
			body.WriteByte('\n')
			if notes := strings.TrimSpace(entry.Notes()); notes != "" {
				fmt.Fprintf(&body, "  - Notes: %s\n", markdownText(notes))
			}
		}
	}
	return body.String()
}

var markdownEscaper = strings.NewReplacer(
	"\\", "\\\\", "\n", " ", "\r", " ", "`", "\\`", "*", "\\*", "_", "\\_",
	"[", "\\[", "]", "\\]", "<", "\\<", ">", "\\>", "#", "\\#",
)

func markdownText(s string) string { return markdownEscaper.Replace(s) }

type submissionPayload struct {
	Deck    values.Ref       `json:"deck"`
	Title   string           `json:"title"`
	Entries []submittedEntry `json:"entries"`
}

type submittedEntry struct {
	Ref values.Ref `json:"ref"`
	EntrySpec
}

func (b SubmissionBatch) PayloadJSON() ([]byte, error) {
	payload := submissionPayload{
		Deck: b.deck.Ref(), Title: b.deck.Title(), Entries: make([]submittedEntry, 0, b.Count()),
	}
	for _, entry := range b.entries {
		choice, _ := entry.Decision()
		payload.Entries = append(payload.Entries, submittedEntry{
			Ref: entry.Ref(),
			EntrySpec: EntrySpec{
				ID: entry.ID(), GroupKey: entry.GroupKey(), Title: entry.Title(), Subtitle: entry.Subtitle(),
				Description: entry.Description(), Meta: entry.Meta(), Actions: entry.Actions(),
				Decision: choice.ID, Notes: entry.Notes(), AddedByOwner: entry.IsOwnerAdded(),
			},
		})
	}
	return json.Marshal(payload)
}

// Submission names the persisted batch, its dossier, and the delivered message.
type Submission struct {
	record values.Record
}

func (s Submission) Ref() values.Ref      { return s.record.Ref() }
func (s Submission) Document() values.Ref { return fieldRef(s.record, "document") }
func (s Submission) Message() values.Ref  { return fieldRef(s.record, "message") }
func (s Submission) Target() values.Ref   { return fieldRef(s.record, "targetPane") }
func (s Submission) Count() int           { return numberField(s.record, "count") }
