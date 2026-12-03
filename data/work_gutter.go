package data

import "slices"

// The Work outline's left gutter is a fixed row of one-cell columns. Each
// column is an independent projection of a work item's stored facts: the
// first rule that matches fills the cell, and a column with no match stays
// one blank cell. Columns never share a cell, so one fact never hides another.
const (
	WorkGutterAttention  = "attention"
	WorkGutterRefinement = "refinement"
	WorkGutterPipeline   = "pipeline"
	WorkGutterStarred    = "starred"
	WorkGutterPinned     = "pinned"
	WorkGutterArchived   = "archived"
	WorkGutterSnoozed    = "snoozed"
	WorkGutterSubtasks   = "subtasks"

	// WorkGutterFlags names the record flag group in a column list: it
	// stands for the flag columns the caller passes to ExpandGutterColumns
	// (ui.flagGutterColumns), so every gutter shows the same flags.
	WorkGutterFlags = "flags"

	// WorkGutterBlank fills a column that has nothing to say. The cell is
	// always drawn, so every row keeps the same width.
	WorkGutterBlank = " "
)

// WorkGutterInput contains only the facts the gutter columns project.
type WorkGutterInput struct {
	WorkMarkInput
	UnreadAgentNotes int
	Starred          bool
	Pinned           bool
	Snoozed          bool
	Archived         bool
	// HasSubtasks is true when the item has at least one child work item.
	// Inline notes and Extras rows are not subtasks.
	HasSubtasks bool
}

// WorkGutterCell is one column's cell for one row. CollapsedGlyph, when set,
// replaces Glyph while the row is folded, so a fold marker follows the fold
// state without the row being rebuilt. Key is empty for a blank cell.
type WorkGutterCell struct {
	Column, Key, Label, Meaning string
	Glyph, Tone                 string
	CollapsedGlyph              string
	CollapsedTone               string
}

// LegendGlyph is the glyph a reader sees for the cell: the folded glyph for a
// cell that is blank until folded.
func (c WorkGutterCell) LegendGlyph() string {
	if c.CollapsedGlyph != "" {
		return c.CollapsedGlyph
	}
	return c.Glyph
}

// LegendTone is the tone LegendGlyph is drawn in.
func (c WorkGutterCell) LegendTone() string {
	if c.CollapsedGlyph != "" {
		return c.CollapsedTone
	}
	return c.Tone
}

type workGutterRule struct {
	WorkGutterCell
	match func(WorkGutterInput) bool
}

// WorkGutterColumn is one column: its name (the work.gutterColumns value),
// what it shows, and its cells in precedence order. DedupeStatusIcon lets
// work.markGutterDedupe blank a cell the row's status icon already draws;
// the attention column never sets it, so a blocked item that needs the owner
// keeps its "!".
type WorkGutterColumn struct {
	Name, Label, Meaning string
	DedupeStatusIcon     bool
	rules                []workGutterRule
}

// Cells returns the column's legend entries in precedence order.
func (c WorkGutterColumn) Cells() []WorkGutterCell {
	out := make([]WorkGutterCell, len(c.rules))
	for i, rule := range c.rules {
		out[i] = rule.WorkGutterCell
		out[i].Column = c.Name
	}
	return out
}

func gutterRule(key, glyph, tone, label, meaning string, match func(WorkGutterInput) bool) workGutterRule {
	return workGutterRule{WorkGutterCell: WorkGutterCell{Key: key, Glyph: glyph, Tone: tone, Label: label, Meaning: meaning}, match: match}
}

func gutterReadiness(readiness string) func(WorkGutterInput) bool {
	return func(in WorkGutterInput) bool { return in.Readiness == readiness }
}

// workGutterColumns is the gutter, left to right. Precedence inside a column
// is rule order.
var workGutterColumns = []WorkGutterColumn{
	{Name: WorkGutterAttention, Label: "Attention", Meaning: "what is waiting on you", rules: []workGutterRule{
		gutterRule("needs-you", "!", "work.mark.needs", "Needs you", "Waiting on you: agent question, API gate, pushback or review",
			func(in WorkGutterInput) bool { return workMarkNeedsYou(in.WorkMarkInput) }),
		gutterRule("unread", "•", "icon.unread", "Unread", "An agent left a note you have not read",
			func(in WorkGutterInput) bool { return in.UnreadAgentNotes > 0 }),
	}},
	{Name: WorkGutterRefinement, Label: "Refinement", Meaning: "how far the item is thought through", rules: []workGutterRule{
		gutterRule("idea", "◇", "work.mark.idea", "Idea", "Idea; agents locked out", gutterReadiness(ReadinessIdea)),
		gutterRule("raw", "≈", "work.mark.raw", "Raw", "Raw brain-dump, waiting for the refiner", gutterReadiness(ReadinessRaw)),
		gutterRule("proposal", "✦", "work.mark.proposal", "Proposal", "Refiner proposal waiting for your approval", gutterReadiness(ReadinessProposed)),
		gutterRule("ready", "◆", "work.mark.ready", "Refined", "Refined and ready to work on",
			func(WorkGutterInput) bool { return true }),
	}},
	{Name: WorkGutterPipeline, Label: "Pipeline", Meaning: "where the item is on its way to an agent", DedupeStatusIcon: true, rules: []workGutterRule{
		gutterRule("running", "●", "work.mark.running", "Running", "Picked up by an agent in a pane",
			func(in WorkGutterInput) bool { return workMarkRunning(in.WorkMarkInput) }),
		gutterRule("sent", "◐", "work.mark.sent", "Sent", "Dispatched; awaiting pickup",
			func(in WorkGutterInput) bool { return workMarkSent(in.WorkMarkInput) }),
		gutterRule("queued", "◎", "work.mark.queued", "Queued", "Waiting for the next queue tick",
			func(in WorkGutterInput) bool { return workMarkQueued(in.WorkMarkInput) }),
		gutterRule("done", "✓", "work.mark.done", "Done", "Done or cancelled",
			func(in WorkGutterInput) bool { return workMarkDone(in.WorkMarkInput) }),
	}},
	// The record flags: one column each, so a record that is starred,
	// pinned and archived shows all three at once.
	{Name: WorkGutterStarred, Label: "Starred", Meaning: "you starred it", rules: []workGutterRule{
		gutterRule("starred", "★", "icon.star", "Starred", "Starred", func(in WorkGutterInput) bool { return in.Starred }),
	}},
	{Name: WorkGutterPinned, Label: "Pinned", Meaning: "you pinned it", rules: []workGutterRule{
		gutterRule("pinned", "⌖", "accent", "Pinned", "Pinned", func(in WorkGutterInput) bool { return in.Pinned }),
	}},
	{Name: WorkGutterArchived, Label: "Archived", Meaning: "archived (shown only where archived records are)", rules: []workGutterRule{
		gutterRule("archived", "▣", "muted", "Archived", "Archived", func(in WorkGutterInput) bool { return in.Archived }),
	}},
	{Name: WorkGutterSnoozed, Label: "Snoozed", Meaning: "snoozed until later", rules: []workGutterRule{
		gutterRule("snoozed", "z", "muted", "Snoozed", "Snoozed until later", func(in WorkGutterInput) bool { return in.Snoozed }),
	}},
	{Name: WorkGutterSubtasks, Label: "Subtasks", Meaning: "folded subtasks", rules: []workGutterRule{
		{WorkGutterCell: WorkGutterCell{Key: "subtasks", Glyph: WorkGutterBlank, CollapsedGlyph: "+", CollapsedTone: "accent",
			Label: "Has subtasks", Meaning: "Folded item with subtasks; blank when unfolded or a leaf"},
			match: func(in WorkGutterInput) bool { return in.HasSubtasks }},
	}},
}

// WorkGutterColumnNames returns every column name in the default order.
func WorkGutterColumnNames() []string {
	names := make([]string, len(workGutterColumns))
	for i, col := range workGutterColumns {
		names[i] = col.Name
	}
	return names
}

// FlagGutterColumnNames are the default record flag columns
// (ui.flagGutterColumns): starred, pinned, archived.
func FlagGutterColumnNames() []string {
	return []string{WorkGutterStarred, WorkGutterPinned, WorkGutterArchived}
}

// IsFlagGutterColumn reports whether name is a record flag column (one a
// ui.flagGutterColumns list may name).
func IsFlagGutterColumn(name string) bool {
	return slices.Contains([]string{WorkGutterStarred, WorkGutterPinned, WorkGutterArchived, WorkGutterSnoozed}, name)
}

// ExpandGutterColumns replaces each WorkGutterFlags name in names with the
// flag columns, keeping the order and each name once.
func ExpandGutterColumns(names, flags []string) []string {
	var out []string
	for _, name := range names {
		group := []string{name}
		if name == WorkGutterFlags {
			group = flags
		}
		for _, n := range group {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

// WorkGutterColumns returns the named columns in the order given, skipping
// names that are not a column. Nil names returns every column.
func WorkGutterColumns(names []string) []WorkGutterColumn {
	if names == nil {
		return slices.Clone(workGutterColumns)
	}
	out := make([]WorkGutterColumn, 0, len(names))
	for _, name := range names {
		if i := slices.IndexFunc(workGutterColumns, func(c WorkGutterColumn) bool { return c.Name == name }); i >= 0 {
			out = append(out, workGutterColumns[i])
		}
	}
	return out
}

// WorkGutterCells projects in onto the named columns: exactly one cell per
// column, blank where the column has nothing to show. statusIcon is the
// glyph the row's status icon already draws ("" for none); a column that
// dedupes against it leaves its cell blank rather than repeat the glyph.
func WorkGutterCells(in WorkGutterInput, names []string, statusIcon string) []WorkGutterCell {
	cols := WorkGutterColumns(names)
	cells := make([]WorkGutterCell, len(cols))
	for i, col := range cols {
		cells[i] = WorkGutterCell{Column: col.Name, Glyph: WorkGutterBlank}
		for _, rule := range col.rules {
			if !rule.match(in) {
				continue
			}
			cells[i].Key, cells[i].Label, cells[i].Meaning = rule.Key, rule.Label, rule.Meaning
			if !col.DedupeStatusIcon || statusIcon == "" || rule.Glyph != statusIcon {
				cells[i].Glyph, cells[i].Tone = rule.Glyph, rule.Tone
				cells[i].CollapsedGlyph, cells[i].CollapsedTone = rule.CollapsedGlyph, rule.CollapsedTone
			}
			break
		}
	}
	return cells
}

// WorkGutterKey returns the key of the named column's cell, "" when the
// column is absent or blank.
func WorkGutterKey(cells []WorkGutterCell, column string) string {
	for _, cell := range cells {
		if cell.Column == column {
			return cell.Key
		}
	}
	return ""
}
