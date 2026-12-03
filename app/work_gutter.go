package app

import (
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/widgets/tree"
)

// SetWorkGutterColumns names the Work outline's gutter columns, left to right.
const SetWorkGutterColumns = "work.gutterColumns"

// defaultWorkGutterColumns is work.gutterColumns' default: the flags group
// stands for the shared flag gutter's columns (ui.flagGutterColumns).
var defaultWorkGutterColumns = []string{data.WorkGutterAttention, data.WorkGutterRefinement, data.WorkGutterPipeline, data.WorkGutterFlags, data.WorkGutterSubtasks}

// workGutterColumns is the gutter's columns in the configured order: the
// names in work.gutterColumns that are columns, with "flags" standing for
// the flag gutter's columns (ui.flagGutterColumns), or the default columns
// when none is. It is nil when the gutter is off (work.markGutter or
// outline.gutter), and then the outline keeps its plain one-cell gutter.
func (a *App) workGutterColumns() []string {
	if !a.workMarkGutterEnabled() || !a.outlineGutterEnabled() {
		return nil
	}
	all := data.WorkGutterColumnNames()
	var names []string
	for _, name := range strings.Split(a.workText(SetWorkGutterColumns, strings.Join(defaultWorkGutterColumns, ",")), ",") {
		if name = strings.TrimSpace(name); slices.Contains(all, name) || name == data.WorkGutterFlags {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		names = defaultWorkGutterColumns
	}
	return data.ExpandGutterColumns(names, a.flagGutterColumns())
}

// workGutterColCount is the fixed gutter width, in columns, of a tree of
// kind: the Work columns for a noun with a readiness (a work item), none for
// any other.
func (a *App) workGutterColCount(kind string) int {
	if _, ok := a.schema(kind).Field(data.FieldReadiness); !ok {
		return 0
	}
	return len(a.workGutterColumns())
}

// workGutterInput adds the facts only the gutter columns read to the mark's.
func (a *App) workGutterInput(rec data.Record, mark data.WorkMarkInput, facts map[string]any) data.WorkGutterInput {
	unread, _ := facts["unreadAgentNotes"].(int)
	return data.WorkGutterInput{
		WorkMarkInput: mark, UnreadAgentNotes: unread,
		Starred: rec.IsStarred(), Snoozed: rec.IsSnoozed(a.now()), Archived: rec.IsArchived(),
		Pinned: a.isPinnedRef(rec.Ref()) || rec.Bool(data.PinPinned),
	}
}

func treeGutterCell(cell data.WorkGutterCell) tree.GutterCell {
	return tree.GutterCell{Glyph: cell.Glyph, Tone: cell.Tone, CollapsedGlyph: cell.CollapsedGlyph, CollapsedTone: cell.CollapsedTone}
}

// applyWorkGutter fills a work item row's gutter columns and the granular
// facts beside the summary workMark. The facts are set whether or not the
// gutter is drawn.
func (a *App) applyWorkGutter(rec data.Record, nd *tree.Node, mark data.WorkMarkInput) {
	in := a.workGutterInput(rec, mark, nd.Facts)
	all := data.WorkGutterCells(in, nil, "")
	nd.Facts["workItem"] = true
	nd.Facts["readiness"] = in.Readiness
	nd.Facts["refinementMark"] = data.WorkGutterKey(all, data.WorkGutterRefinement)
	nd.Facts["pipelineMark"] = data.WorkGutterKey(all, data.WorkGutterPipeline)
	nd.Facts["needsAttention"] = data.WorkGutterKey(all, data.WorkGutterAttention) == "needs-you"
	cols := a.workGutterColumns()
	if len(cols) == 0 {
		return
	}
	statusIcon := ""
	if a.workMarkGutterDedupe() {
		statusIcon = nd.Icon
	}
	nd.Gutter, nd.GutterTone = "", ""
	nd.Gutters = nd.Gutters[:0:0]
	for _, cell := range data.WorkGutterCells(in, cols, statusIcon) {
		nd.Gutters = append(nd.Gutters, treeGutterCell(cell))
	}
}

// finishWorkGutters completes the gutter once a task tree's rows are all in
// place: each work item learns whether it has subtasks (its subtasks cell
// then shows "+" only while it is folded), and every other row (a group
// header, an Extras row, an inline note) is padded to the same columns.
func (a *App) finishWorkGutters(nodes []tree.Node) {
	cols := a.workGutterColumns()
	if len(cols) == 0 {
		return
	}
	markWorkSubtasks(nodes, slices.Index(cols, data.WorkGutterSubtasks))
	views.AlignGutterColumns(nodes, len(cols))
}

func isWorkItemNode(nd tree.Node) bool { return nd.Facts["workItem"] == true }

// markWorkSubtasks sets the hasSubtasks fact on every work item row and, when
// the subtasks column is shown (col >= 0), its cell.
func markWorkSubtasks(nodes []tree.Node, col int) {
	for i := range nodes {
		nd := &nodes[i]
		markWorkSubtasks(nd.Children, col)
		if !isWorkItemNode(*nd) {
			continue
		}
		has := slices.ContainsFunc(nd.Children, isWorkItemNode)
		nd.Facts["hasSubtasks"] = has
		if col < 0 || col >= len(nd.Gutters) {
			continue
		}
		cell := data.WorkGutterCells(data.WorkGutterInput{HasSubtasks: has}, []string{data.WorkGutterSubtasks}, "")[0]
		// An alias row repeats an item's row, so the cells are copied before
		// one of them changes.
		nd.Gutters = slices.Clone(nd.Gutters)
		nd.Gutters[col] = treeGutterCell(cell)
	}
}
