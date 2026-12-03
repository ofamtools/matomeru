package app

import (
	"slices"

	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

// Cell focus: on a record page drawn with show.cellFocus, a row's cells are
// focusable nodes that share the fact cellRow and number their column in
// cellCol. h and l move between the cells of the focused row (at its first
// or last cell they fall through to today's move: back to the list, or the
// next column of the page); j and k move to the same column of the next or
// previous row, the column remembered across rows that have fewer columns.
// Anything that is not a cell is a row of its own. The rule reads only those
// facts, never a noun, a field or a page.

// cellAt is a focusable node as a cell: its row and column, ok false when
// the node is not a cell.
type cellAt struct {
	id, row, region string
	col             int
	cell            bool
}

// cellNodes is nodes with their cell facts read from root.
func cellNodes(root ui.ViewNode, nodes []ui.FocusNode) []cellAt {
	out := make([]cellAt, 0, len(nodes))
	for _, n := range nodes {
		c := cellAt{id: n.ID, row: n.ID, region: n.Region}
		if nd := root.Find(n.ID); nd != nil {
			row, hasRow := nd.Facts[views.FactCellRow].(string)
			col, hasCol := nd.Facts[views.FactCellCol].(int)
			if hasRow && hasCol {
				c.row, c.col, c.cell = row, col, true
			}
		}
		out = append(out, c)
	}
	return out
}

// cellStep is where a motion moves the focus from focus among nodes of
// root: the target node's ID, and ok false when the motion is not a cell
// move (h or l off a cell or past its row's cells, j or k out of the region
// or between two rows that are not cells), so the caller's own move
// applies. j or k onto a row of cells lands on the wanted column. want is the column
// j and k keep; h and l set it.
func cellStep(root ui.ViewNode, nodes []ui.FocusNode, focus, motion string, count int, want *int) (string, bool) {
	cells := cellNodes(root, nodes)
	cur := slices.IndexFunc(cells, func(c cellAt) bool { return c.id == focus })
	if cur < 0 {
		return "", false
	}
	switch motion {
	case "motion.left", "motion.right":
		if !cells[cur].cell {
			return "", false
		}
		return cellSideways(cells, cur, motion == "motion.right", want)
	case "motion.down", "motion.up":
		dir := count
		if motion == "motion.up" {
			dir = -count
		}
		return cellVertical(cells, cur, dir, want)
	}
	return "", false
}

// cellSideways is the next cell of the focused row toward right (or left).
func cellSideways(cells []cellAt, cur int, right bool, want *int) (string, bool) {
	from := cells[cur]
	best := -1
	for i, c := range cells {
		if sameRowToward(from, c, right) && (best < 0 || closerCol(c.col, cells[best].col, right)) {
			best = i
		}
	}
	if best < 0 {
		return "", false
	}
	*want = cells[best].col
	return cells[best].id, true
}

// sameRowToward reports whether c is another cell of from's row on the
// right (or left) of it.
func sameRowToward(from, c cellAt, right bool) bool {
	if !c.cell || c.row != from.row {
		return false
	}
	if right {
		return c.col > from.col
	}
	return c.col < from.col
}

// closerCol reports whether column a is nearer the move's start than b:
// the lower column moving right, the higher moving left.
func closerCol(a, b int, right bool) bool {
	if right {
		return a < b
	}
	return a > b
}

// cellRows groups cells of region into rows: the cells sharing a row, and
// each other node a row of its own; at is the row holding id.
func cellRows(cells []cellAt, region, id string) (rows [][]cellAt, at int) {
	at = -1
	for _, c := range cells {
		if c.region != region {
			continue
		}
		if n := len(rows); n > 0 && rows[n-1][0].cell && c.cell && rows[n-1][0].row == c.row {
			rows[n-1] = append(rows[n-1], c)
		} else {
			rows = append(rows, []cellAt{c})
		}
		if c.id == id {
			at = len(rows) - 1
		}
	}
	return rows, at
}

// cellVertical moves dir rows within the focused node's region and picks
// the target row's cell nearest the wanted column.
func cellVertical(cells []cellAt, cur int, dir int, want *int) (string, bool) {
	rows, at := cellRows(cells, cells[cur].region, cells[cur].id)
	to := at + dir
	// Leaving the region, or a move between rows that are not cells, is the
	// caller's own move.
	if at < 0 || to < 0 || to >= len(rows) || (!cells[cur].cell && !rows[to][0].cell) {
		return "", false
	}
	return nearestCell(rows[to], *want).id, true
}

// nearestCell is the cell of row in column want, else the nearest column
// to it (the last column for a want past the row, the first for one
// before it).
func nearestCell(row []cellAt, want int) cellAt {
	best := row[0]
	for _, c := range row[1:] {
		if abs(c.col-want) < abs(best.col-want) {
			best = c
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// cellFocusEnabled reports whether record pages focus cells (show.cellFocus).
func (a *App) cellFocusEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetShowCellFocus, true)
}

// cellMotion is a motion on a cell of the drawn page (the Show tab or an
// index pane): the focus on the target cell, ok false when the motion is
// not a cell move. A motion row with the argument cells false (esc back to
// the list) skips the cells.
func (a *App) cellMotion(s core.State, c core.Command) (core.StepResult, bool) {
	if !a.cellFocusEnabled() || c.Args["cells"] == false {
		return core.StepResult{}, false
	}
	root := a.View(s)
	target, ok := cellStep(root, ui.Focusables(root, regionRoots), s.ActiveFrame().FocusID, c.ID, c.Times(), &a.nav.cellCol)
	if !ok {
		return core.StepResult{}, false
	}
	if a.clearShowScroll() {
		a.viewMemo.gen++ // a focus move ends explicit Show scrolling
	}
	return core.Next(withFocus(s, target)), true
}

// showMotion is a motion on a Show page: a cell move (cellMotion), else an
// explicit Show scroll (showScrollMotion); ok false leaves it to the
// page's other moves.
func (a *App) showMotion(s core.State, c core.Command) (core.StepResult, bool) {
	if res, ok := a.cellMotion(s, c); ok {
		return res, true
	}
	return a.showScrollMotion(s, c)
}

// registerShowTargets registers showMotion for a Show page drawn outside a
// modal: on every node scoped show and on the two columns it scrolls, so a
// table drawn inside the page (its own target) moves first.
func (a *App) registerShowTargets(_ core.State, root ui.ViewNode, reg *traits.TargetRegistry) {
	if a.topModal() != nil {
		return
	}
	target := a.stateTarget(a.showMotion)
	walkNodes(&root, func(n *ui.ViewNode) {
		if n.ID != "" && (n.Scope == views.ScopeShow || n.ID == "show.props.scroll" || n.ID == "show.related") {
			reg.Register(n.ID, target)
		}
	})
}
