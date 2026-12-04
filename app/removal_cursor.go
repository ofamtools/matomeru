package app

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/table"
	"ofam.dev/ochazuke/widgets/tree"
)

// removalCursorEnabled reports ui.archiveCursorNeighbour (default on).
func (a *App) removalCursorEnabled() bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return true
	}
	return a.cfg.Settings.Bool(SetArchiveCursorNeighbour, true)
}

// stepOffLeaving returns a step that moves the focused list's cursor off the
// rows about to leave it (refs), or nil when the cursor is not on one of
// them. The cursor goes to the next row down in the same region (the same
// group of a table, the same parent in a tree), else to the row above. The
// row is anchored by its ID, so the list reload after the change keeps it.
// leaves says whether rows leave the list with the given ID at all (an
// archive leaves a list that hides archived records). The step is computed
// now, while the list is the one the key was pressed on, and run later,
// after any confirmation, right before the change.
func (a *App) stepOffLeaving(s core.State, refs []core.Ref, leaves func(listID string) bool) func() {
	if len(refs) == 0 || !a.removalCursorEnabled() {
		return nil
	}
	gone := make(map[string]bool, len(refs))
	for _, ref := range refs {
		gone[ref.ID] = true
	}
	if tm, kind, treeID, _, _, ok := a.activeSelectionTree(s); ok {
		if !leaves(treeID) {
			return nil
		}
		id := treeNeighbourID(tm, gone)
		if id == "" {
			return nil
		}
		return func() {
			if tm.Select(id) {
				a.syncIndexTreeToTable(treeID, kind, tm)
			}
		}
	}
	if tbl, tableID, ok := a.activeSelectionTable(s); ok {
		if !leaves(tableID) {
			return nil
		}
		return stepOffTable(tbl, gone)
	}
	return nil
}

// stepOffTable returns the step that moves tbl's cursor to the neighbour of
// its focused row when that row leaves with gone (tableNeighbourID), or nil
// when the focused row stays or no row is left.
func stepOffTable(tbl *table.Model, gone map[string]bool) func() {
	id := tableNeighbourID(tbl, gone)
	if id == "" {
		return nil
	}
	return func() { selectTableRowID(tbl, id) }
}

// leavesOnArchive: an archived row leaves every list that hides archived
// records.
func (a *App) leavesOnArchive(listID string) bool { return !a.treeShowArchived(listID) }

// leavesOnRestore: a restored row leaves a list of archived records only.
func (a *App) leavesOnRestore(listID string) bool {
	return a.tableArchiveStatus(listID) == data.ArchiveArchived
}

// regionStep says how a row below the focused one relates to its region.
type regionStep int

const (
	regionIn   regionStep = iota // a row of the same region
	regionSkip                   // a row inside the leaving row (its subtree)
	regionEnd                    // the first row past the region
)

// neighbourIndex is the shared scan behind the cursor step: the first row
// that stays going down inside the region, else the nearest row above that
// stays, else any row below that stays; -1 when none does.
func neighbourIndex(n, focused int, region func(int) regionStep, stays func(int) bool) int {
	if j := downInRegion(n, focused, region, stays); j >= 0 {
		return j
	}
	for j := focused - 1; j >= 0; j-- {
		if stays(j) {
			return j
		}
	}
	for j := focused + 1; j < n; j++ {
		if stays(j) {
			return j
		}
	}
	return -1
}

func downInRegion(n, focused int, region func(int) regionStep, stays func(int) bool) int {
	for j := focused + 1; j < n; j++ {
		switch region(j) {
		case regionSkip:
			continue
		case regionEnd:
			return -1
		}
		if stays(j) {
			return j
		}
	}
	return -1
}

// runStep runs a cursor step from stepOffLeaving (nil does nothing).
func runStep(step func()) {
	if step != nil {
		step()
	}
}

// treeLeaving marks the flattened rows that leave with gone: a record in
// gone, or any row under one. Group nodes leave only with their parent.
func treeLeaving(rows []tree.VisibleRow, gone map[string]bool) []bool {
	leaving := make([]bool, len(rows))
	byID := make(map[string]bool, len(rows))
	for i, r := range rows {
		leaving[i] = !isQueryGroupNode(r.Node) && gone[recordNodeID(r.Node)] || byID[r.ParentID]
		byID[r.ID] = leaving[i]
	}
	return leaving
}

// focusedTreeIndex is the index of tm's selected row in rows, or -1.
func focusedTreeIndex(tm *tree.Model, rows []tree.VisibleRow) int {
	for i, r := range rows {
		if !r.Draft && r.ID == tm.SelectedID {
			return i
		}
	}
	return -1
}

// treeNeighbourID is the row the cursor goes to when the focused row (and
// everything under it) leaves tm: the next sibling down that stays, else
// the nearest row above that stays, else any row below that stays. Group
// nodes are never a target. It returns "" when the focused row stays.
func treeNeighbourID(tm *tree.Model, gone map[string]bool) string {
	rows := tm.Flatten()
	leaving := treeLeaving(rows, gone)
	focused := focusedTreeIndex(tm, rows)
	if focused < 0 || !leaving[focused] {
		return ""
	}
	at := rows[focused]
	region := func(j int) regionStep {
		r := rows[j]
		switch {
		case r.Depth > at.Depth:
			return regionSkip
		case r.Depth < at.Depth || r.ParentID != at.ParentID || isQueryGroupNode(r.Node):
			return regionEnd
		}
		return regionIn
	}
	stays := func(i int) bool { return !leaving[i] && !rows[i].Draft && !isQueryGroupNode(rows[i].Node) }
	if j := neighbourIndex(len(rows), focused, region, stays); j >= 0 {
		return rows[j].ID
	}
	return ""
}

// tableNeighbourID is treeNeighbourID for a table: the next row down in the
// focused row's group, else the nearest row above, else any row below.
func tableNeighbourID(tbl *table.Model, gone map[string]bool) string {
	items := tbl.Items()
	focused := tbl.SelectedIdx
	if focused < 0 || focused >= len(items) || items[focused].Header || !tableRowLeaving(items[focused].Row, gone) {
		return ""
	}
	region := func(j int) regionStep {
		if items[j].Header {
			return regionEnd
		}
		return regionIn
	}
	stays := func(i int) bool { return !items[i].Header && !tableRowLeaving(items[i].Row, gone) }
	if j := neighbourIndex(len(items), focused, region, stays); j >= 0 {
		return items[j].Row.ID
	}
	return ""
}

func tableRowLeaving(row table.Row, gone map[string]bool) bool {
	if row.Ref != nil && row.Ref.ID != "" {
		return gone[row.Ref.ID]
	}
	return gone[row.ID]
}
