package decks

import "ofam.dev/matomeru/subsystems/values"

const (
	DeckKind       = "review_deck"
	EntryKind      = "review_entry"
	SubmissionKind = "review_submission"

	TargetOriginal = "original"
	TargetNewAgent = "new_agent"
	TargetPane     = "pane"
)

// DeckSpec describes a deck and its initial groups and cards.
type DeckSpec struct {
	Title          string         `json:"title"`
	Description    string         `json:"description,omitempty"`
	Task           values.Ref     `json:"task,omitempty"`
	Lane           values.Ref     `json:"lane,omitempty"`
	OriginPane     values.Ref     `json:"originPane,omitempty"`
	WebURL         string         `json:"webUrl,omitempty"`
	DefaultActions []ActionChoice `json:"defaultActions,omitempty"`
	Groups         []GroupSpec    `json:"groups,omitempty"`
	Entries        []EntrySpec    `json:"entries,omitempty"`
}

type ActionChoice struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Tone        string `json:"tone"`
}

type GroupSpec struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type EntrySpec struct {
	ID           string         `json:"id,omitempty"`
	GroupKey     string         `json:"groupKey"`
	Title        string         `json:"title"`
	Subtitle     string         `json:"subtitle,omitempty"`
	Description  string         `json:"description,omitempty"`
	Meta         values.Map     `json:"meta,omitempty"`
	Actions      []ActionChoice `json:"actions,omitempty"`
	Decision     string         `json:"decision,omitempty"`
	Notes        string         `json:"notes,omitempty"`
	AddedByOwner bool           `json:"addedByOwner,omitempty"`
}

// EntryPatch applies only the supplied properties. An empty decision clears it.
type EntryPatch struct {
	Title    *string `json:"title,omitempty"`
	GroupKey *string `json:"groupKey,omitempty"`
	Decision *string `json:"decision,omitempty"`
	Notes    *string `json:"notes,omitempty"`
}

type SubmitTarget struct {
	Mode    string     `json:"mode"`
	Pane    values.Ref `json:"pane,omitempty"`
	Harness string     `json:"harness,omitempty"`
	Cwd     string     `json:"cwd,omitempty"`
	Note    string     `json:"note,omitempty"`
}

// Spawner starts an agent through the host's terminal adapter. A retry
// with the same persisted submission ref must reuse the same pane.
type Spawner interface {
	Spawn(submission values.Ref, target SubmitTarget) (values.Ref, error)
}
