package views

import (
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/ui"
)

// The task lane strip is the line under a task row: one block of cells per
// top-level lane of the task, a cell for the lane and one more for each lane
// below it, each on its status' background.
const (
	// TaskLaneRootGlyph is the cell of a top-level lane, the head of its block.
	TaskLaneRootGlyph = "▪"
	// TaskLaneChildGlyph is the cell of a lane below a top-level lane.
	TaskLaneChildGlyph = " "
	// TaskLaneSeparator stands between two top-level lanes' blocks.
	TaskLaneSeparator = "  "
)

// The lane.cell.* tones (internal/config/theme_tokens.json), one per status
// group a lane strip cell can show.
const (
	LaneCellNeutral   = "lane.cell.neutral"
	LaneCellPlanned   = "lane.cell.planned"
	LaneCellRunning   = "lane.cell.running"
	LaneCellReview    = "lane.cell.review"
	LaneCellDone      = "lane.cell.done"
	LaneCellParked    = "lane.cell.parked"
	LaneCellCancelled = "lane.cell.cancelled"
)

// laneCellTones maps a laneStatus to its cell tone; a status it does not
// name draws neutral.
var laneCellTones = map[string]string{
	"planned":   LaneCellPlanned,
	"planning":  LaneCellPlanned,
	"running":   LaneCellRunning,
	"working":   LaneCellRunning,
	"active":    LaneCellRunning,
	"review":    LaneCellReview,
	"gate_api":  LaneCellReview,
	"pushback":  LaneCellReview,
	"done":      LaneCellDone,
	"merged":    LaneCellDone,
	"parked":    LaneCellParked,
	"cancelled": LaneCellCancelled,
	"canceled":  LaneCellCancelled,
	"blocked":   LaneCellCancelled,
}

// LaneCellTone returns the lane.cell.* tone of a lane status.
func LaneCellTone(status string) string {
	if tone, ok := laneCellTones[strings.ToLower(strings.TrimSpace(status))]; ok {
		return tone
	}
	return LaneCellNeutral
}

// TaskLaneStripRuns returns a task's lane strip: per top-level lane one root
// cell and one cell per lane below it (depth first, in the lanes' order),
// blocks separated by TaskLaneSeparator. It is nil for no lanes.
func TaskLaneStripRuns(lanes []data.WorkExtraLane) []ui.InlineRun {
	if len(lanes) == 0 {
		return nil
	}
	var out []ui.InlineRun
	var walk func(children []data.WorkExtraLane)
	walk = func(children []data.WorkExtraLane) {
		for _, c := range children {
			out = append(out, ui.InlineRun{Text: TaskLaneChildGlyph, Tone: LaneCellTone(c.Status)})
			walk(c.Children)
		}
	}
	for i, l := range lanes {
		if i > 0 {
			out = append(out, ui.InlineRun{Text: TaskLaneSeparator})
		}
		out = append(out, ui.InlineRun{Text: TaskLaneRootGlyph, Tone: LaneCellTone(l.Status)})
		walk(l.Children)
	}
	return out
}

// AppendTaskLaneStripRuns returns a row's label runs with the lane strip on
// the line below: base, or label's runs (Markdown runs when markdown is set)
// when base is empty. With no lanes it returns base unchanged.
func AppendTaskLaneStripRuns(base []ui.InlineRun, label string, markdown bool, lanes []data.WorkExtraLane) []ui.InlineRun {
	if len(lanes) == 0 {
		return base
	}
	out := make([]ui.InlineRun, 0, len(base)+2)
	switch {
	case len(base) > 0:
		out = append(out, base...)
	case markdown:
		out = append(out, ui.MarkdownInlineRuns(label)...)
	default:
		out = append(out, ui.InlineRun{Text: label})
	}
	out = append(out, ui.InlineRun{Text: "\n"})
	return append(out, TaskLaneStripRuns(lanes)...)
}
