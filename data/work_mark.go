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

// badge is the readable word the outline shows beside the row; empty draws no
// badge. badgeUnless names node facts under which another badge already says
// the same thing, so a row never repeats itself.
type workMarkRule struct {
	WorkMark
	color       string
	badge       string
	badgeUnless string
	match       func(WorkMarkInput) bool
}

// Priority is the row order. Completion precedes readiness, while attention
// and live execution facts still take precedence over completion.
// Colors follow the Neon Work proposal's gutter palette.
var workMarkRules = []workMarkRule{
	{
		WorkMark:    WorkMark{Key: "needs-you", Glyph: "!", Tone: "work.mark.needs", Label: "Needs you", Meaning: "Waiting on you: agent question, API gate, pushback or review"},
		color:       "#e0af68",
		badge:       "needs you",
		badgeUnless: `agentStatus == "needs_you"`,
		match:       workMarkNeedsYou,
	},
	{
		WorkMark:    WorkMark{Key: "running", Glyph: "●", Tone: "work.mark.running", Label: "Running", Meaning: "Picked up by an agent in a pane"},
		color:       "#9ece6a",
		badge:       "running",
		badgeUnless: `agentStatus == "working"`,
		match:       workMarkRunning,
	},
	{
		WorkMark: WorkMark{Key: "sent", Glyph: "◐", Tone: "work.mark.sent", Label: "Sent", Meaning: "Dispatched; awaiting pickup"},
		color:    "#7dcfff",
		badge:    "sent",
		match:    workMarkSent,
	},
	{
		WorkMark:    WorkMark{Key: "queued", Glyph: "◎", Tone: "work.mark.queued", Label: "Queued", Meaning: "Waiting for the next queue tick"},
		color:       "#7aa2f7",
		badge:       "queued",
		badgeUnless: `agentStatus == "queued"`,
		match:       workMarkQueued,
	},
	{
		WorkMark: WorkMark{Key: "done", Glyph: "✓", Tone: "work.mark.done", Label: "Done", Meaning: "Done or cancelled; ◦ = unreviewed"},
		color:    "#5e8050",
		match:    workMarkDone,
	},
	{
		WorkMark: WorkMark{Key: "proposal", Glyph: "✦", Tone: "work.mark.proposal", Label: "Proposal", Meaning: "Refiner proposal"},
		color:    "#e0af68",
		badge:    "proposal",
		match:    func(in WorkMarkInput) bool { return in.Readiness == "proposed" },
	},
	{
		WorkMark: WorkMark{Key: "raw", Glyph: "≈", Tone: "work.mark.raw", Label: "Raw", Meaning: "Raw brain-dump"},
		color:    "#f7768e",
		badge:    "raw",
		match:    func(in WorkMarkInput) bool { return in.Readiness == "raw" },
	},
	{
		WorkMark: WorkMark{Key: "idea", Glyph: "◇", Tone: "work.mark.idea", Label: "Idea", Meaning: "Idea; agents locked out"},
		color:    "#bb9af7",
		badge:    "idea",
		match:    func(in WorkMarkInput) bool { return in.Readiness == "idea" },
	},
	{
		WorkMark: WorkMark{Key: "ready", Glyph: "○", Tone: "work.mark.ready", Label: "Ready", Meaning: "Refined backlog"},
		color:    "#727d9e",
		badge:    "ready",
		match:    func(WorkMarkInput) bool { return true },
	},
}

func workMarkDone(in WorkMarkInput) bool {
	return in.WorkStatus == "done" || in.WorkStatus == "cancelled"
}

func workMarkNeedsYou(in WorkMarkInput) bool {
	return in.NeedsYou || slices.Contains(in.LaneStates, "gate_api") ||
		slices.Contains(in.LaneStates, "pushback") ||
		(in.WorkStatus == "done" && !in.OwnerReviewed && slices.Contains(in.LaneStates, "review"))
}

func workMarkRunning(in WorkMarkInput) bool {
	return in.AgentWorking || slices.Contains(in.LaneStates, "running")
}

func workMarkSent(in WorkMarkInput) bool { return in.Dispatched }

func workMarkQueued(in WorkMarkInput) bool { return in.Queued && !workMarkDone(in) }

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

// WorkUnreviewedGlyph marks finished work the owner has not reviewed. It is
// not the unread-note dot, so a row never shows one glyph with two meanings.
const WorkUnreviewedGlyph = "◦"

// WorkMarkBadgeRules projects the optional indicators from node facts: the
// review dot, and one readable word per mark (raw, idea, queued, running...)
// so a row says what it is without the reader knowing the glyphs. They leave
// the single work glyph intact and use the same theme vocabulary.
func WorkMarkBadgeRules() []BadgeRule {
	rules := []BadgeRule{{When: "workMarkUnreviewed && workUnreviewedDoneDot", Text: WorkUnreviewedGlyph, Tone: "work.mark.done"}}
	for _, rule := range workMarkRules {
		if rule.badge == "" {
			continue
		}
		when := `workMarkBadge && workMark == "` + rule.Key + `"`
		if rule.badgeUnless != "" {
			when += " && !(" + rule.badgeUnless + ")"
		}
		rules = append(rules, BadgeRule{When: when, Text: rule.badge, Tone: rule.Tone})
	}
	return rules
}
