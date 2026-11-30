package data

import "slices"

// WorkMarkInput contains only the facts needed to project a work item's mark.
type WorkMarkInput struct {
	Readiness     string // idea, raw, proposed, refined; empty means refined
	WorkStatus    string // todo, active, blocked, done, cancelled
	OwnerReviewed bool
	NeedsYou      bool
	LaneStates    []string
	Queued        bool
	Dispatched    bool
	AgentWorking  bool // an agent picked the task up and is executing it
}

// WorkMark is a single gutter glyph with semantic styling and legend text.
// Unreviewed adds an optional review indicator to the done mark.
type WorkMark struct {
	Glyph, Key, Tone, Label, Meaning string
	Unreviewed                       bool
}

type workMarkRule struct {
	WorkMark
	color string
	match func(WorkMarkInput) bool
}

// Priority is the row order. Completion precedes readiness, while attention
// and live execution facts still take precedence over completion.
// Colors follow the Neon Work proposal's gutter palette.
var workMarkRules = []workMarkRule{
	{
		WorkMark: WorkMark{Key: "needs-you", Glyph: "!", Tone: "work.mark.needs", Label: "Needs you", Meaning: "Waiting on you: agent question, API gate, pushback or review"},
		color:    "#e0af68",
		match: func(in WorkMarkInput) bool {
			return in.NeedsYou || slices.Contains(in.LaneStates, "gate_api") ||
				slices.Contains(in.LaneStates, "pushback") ||
				(in.WorkStatus == "done" && !in.OwnerReviewed && slices.Contains(in.LaneStates, "review"))
		},
	},
	{
		WorkMark: WorkMark{Key: "running", Glyph: "●", Tone: "work.mark.running", Label: "Running", Meaning: "Picked up by an agent in a pane"},
		color:    "#9ece6a",
		match: func(in WorkMarkInput) bool {
			return in.AgentWorking || slices.Contains(in.LaneStates, "running")
		},
	},
	{
		WorkMark: WorkMark{Key: "sent", Glyph: "◐", Tone: "work.mark.sent", Label: "Sent", Meaning: "Dispatched; awaiting pickup"},
		color:    "#7dcfff",
		match:    func(in WorkMarkInput) bool { return in.Dispatched },
	},
	{
		WorkMark: WorkMark{Key: "queued", Glyph: "◎", Tone: "work.mark.queued", Label: "Queued", Meaning: "Waiting for the next queue tick"},
		color:    "#7aa2f7",
		match:    func(in WorkMarkInput) bool { return in.Queued && !workMarkDone(in) },
	},
	{
		WorkMark: WorkMark{Key: "done", Glyph: "✓", Tone: "work.mark.done", Label: "Done", Meaning: "Done or cancelled; • = unreviewed"},
		color:    "#5e8050",
		match:    workMarkDone,
	},
	{
		WorkMark: WorkMark{Key: "proposal", Glyph: "✦", Tone: "work.mark.proposal", Label: "Proposal", Meaning: "Refiner proposal"},
		color:    "#e0af68",
		match:    func(in WorkMarkInput) bool { return in.Readiness == "proposed" },
	},
	{
		WorkMark: WorkMark{Key: "raw", Glyph: "≈", Tone: "work.mark.raw", Label: "Raw", Meaning: "Raw brain-dump"},
		color:    "#f7768e",
		match:    func(in WorkMarkInput) bool { return in.Readiness == "raw" },
	},
	{
		WorkMark: WorkMark{Key: "idea", Glyph: "◇", Tone: "work.mark.idea", Label: "Idea", Meaning: "Idea; agents locked out"},
		color:    "#bb9af7",
		match:    func(in WorkMarkInput) bool { return in.Readiness == "idea" },
	},
	{
		WorkMark: WorkMark{Key: "ready", Glyph: "○", Tone: "work.mark.ready", Label: "Ready", Meaning: "Refined backlog"},
		color:    "#727d9e",
		match:    func(WorkMarkInput) bool { return true },
	},
}

func workMarkDone(in WorkMarkInput) bool {
	return in.WorkStatus == "done" || in.WorkStatus == "cancelled"
}

// DeriveWorkMark returns the first matching mark without reading stored records.
func DeriveWorkMark(in WorkMarkInput) WorkMark {
	for _, rule := range workMarkRules {
		if rule.match(in) {
			mark := rule.WorkMark
			mark.Unreviewed = mark.Key == "done" && !in.OwnerReviewed
			return mark
		}
	}
	return WorkMark{}
}

// WorkMarkCatalog returns independent legend entries in evaluation priority order.
func WorkMarkCatalog() []WorkMark {
	marks := make([]WorkMark, len(workMarkRules))
	for i, rule := range workMarkRules {
		marks[i] = rule.WorkMark
	}
	return marks
}

// DefaultWorkMarkTheme returns a fresh token map using ochazuke's #RRGGBB format.
func DefaultWorkMarkTheme() map[string]string {
	colors := make(map[string]string, len(workMarkRules))
	for _, rule := range workMarkRules {
		colors[rule.Tone] = rule.color
	}
	return colors
}

// WorkMarkBadgeRules projects the optional review indicator from node facts.
// It leaves the single work glyph intact and uses the same theme vocabulary.
func WorkMarkBadgeRules() []BadgeRule {
	return []BadgeRule{{When: "workMarkUnreviewed && workUnreviewedDoneDot", Text: "•", Tone: "work.mark.done"}}
}
