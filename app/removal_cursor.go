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
		id := tableNeighbourID(tbl, gone)
		if id == "" {
			return nil
		}
		return func() { selectTableRowID(tbl, id) }
	}
	return nil
}

// leavesOnArchive: an archived row leaves every list that hides archived
// records.
func (a *App) leavesOnArchive(listID string) bool { return !a.treeShowArchived(listID) }

// leavesOnRestore: a restored row leaves a list of archived records only.
func (a *App) leavesOnRestore(listID string) bool {
	return a.tableArchiveStatus(listID) == data.ArchiveArchived
}

// treeNeighbourID is the row the cursor goes to when the focused row (and
// everything under it) leaves tm: the next sibling down that stays, else
// the nearest row above that stays, else any row below that stays. A row
// leaves with its record in gone or with an ancestor that leaves. Group
// nodes are never a target. It returns "" when the focused row stays.
func treeNeighbourID(tm *tree.Model, gone map[string]bool) string {
	rows := tm.Flatten()
	leaving := make([]bool, len(rows))
	leavingByID := make(map[string]bool, len(rows))
	focused := -1
	for i, r := range rows {
		leaving[i] = !isQueryGroupNode(r.Node) && gone[recordNodeID(r.Node)] || leavingByID[r.ParentID]
		leavingByID[r.ID] = leaving[i]
		if !r.Draft && r.ID == tm.SelectedID {
			focused = i
		}
	}
	if focused < 0 || !leaving[focused] {
		return ""
	}
	stays := func(i int) bool { return !leaving[i] && !rows[i].Draft && !isQueryGroupNode(rows[i].Node) }
	at := rows[focused]
	for j := focused + 1; j < len(rows); j++ {
		r := rows[j]
		if r.Depth > at.Depth {
			continue
		}
		if r.Depth < at.Depth || r.ParentID != at.ParentID || isQueryGroupNode(r.Node) {
			break
		}
		if stays(j) {
			return r.ID
		}
	}
	for j := focused - 1; j >= 0; j-- {
		if stays(j) {
			return rows[j].ID
		}
	}
	for j := focused + 1; j < len(rows); j++ {
		if stays(j) {
			return rows[j].ID
		}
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
	stays := func(i int) bool { return !items[i].Header && !tableRowLeaving(items[i].Row, gone) }
	for j := focused + 1; j < len(items) && !items[j].Header; j++ {
		if stays(j) {
			return items[j].Row.ID
		}
	}
	for j := focused - 1; j >= 0; j-- {
		if stays(j) {
			return items[j].Row.ID
		}
	}
	for j := focused + 1; j < len(items); j++ {
		if stays(j) {
			return items[j].Row.ID
		}
	}
	return ""
}

func tableRowLeaving(row table.Row, gone map[string]bool) bool {
	if row.Ref != nil && row.Ref.ID != "" {
		return gone[row.Ref.ID]
	}
	return gone[row.ID]
}
