package app

import (
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/input"
	"ofam.dev/ochazuke/widgets/tree"
)

// Outline inline-edit flow: what an editing key does at the edges of a task.
//
//   - Backspace on an empty new task (the draft Enter, o or O made) removes the
//     draft and edits the task it was made from again, cursor at its end
//     (outline.backspaceRemovesEmptyNew).
//   - Escape or ctrl+c on an empty new task lands on that same task, never on
//     whatever row the tree falls back to.
//   - A Readline motion that cannot move further inside the task (char, word
//     or line start/end at the first or last character; up or down on the
//     first or last line) saves the task and goes on editing the task drawn
//     before or after it (outline.editSpill).

// The settings that switch the flow off.
const (
	SetOutlineBackspaceRemovesEmptyNew = "outline.backspaceRemovesEmptyNew"
	SetOutlineEditSpill                = "outline.editSpill"
)

// outlineEditReadline applies one Readline editing command to the active
// inline edit, spilling across tasks at its edges. Both the Outline modal and
// a page tree in outline-edit route their Readline commands here.
func (a *App) outlineEditReadline(c core.Command) {
	tm, meta, ok := a.activeEditTree()
	if !ok {
		return
	}
	if meta.treeID == featuresOutlineTree {
		tm.HandleEditCommand(c)
		return
	}
	if c.ID == input.CmdBackspace && a.returnFromEmptyDraft(tm, meta) {
		return
	}
	if dir := outlineEditEdge(tm.Edit(), c.ID); dir != 0 && a.outlineEditSpillEnabled() {
		if a.outlineEditSpill(tm, meta, dir) {
			return
		}
	}
	tm.HandleEditCommand(c)
}

// outlineEditVertical moves the inline edit's cursor one line up (delta -1)
// or down (+1) inside a multi-line task, else spills into the task drawn
// before or after it. It reports whether it moved.
func (a *App) outlineEditVertical(delta int) bool {
	tm, meta, ok := a.activeEditTree()
	if !ok || meta.treeID == featuresOutlineTree || !a.outlineEditSpillEnabled() {
		return false
	}
	ed := tm.Edit()
	if ed == nil {
		return false
	}
	text := []rune(ed.Value())
	cur := min(max(ed.Cursor(), 0), len(text))
	lineStart := lastIndexRune(text[:cur], '\n') + 1
	col := cur - lineStart
	if delta < 0 && lineStart > 0 {
		prevStart := lastIndexRune(text[:lineStart-1], '\n') + 1
		moveEditCursor(tm, cur, min(prevStart+col, lineStart-1))
		return true
	}
	if delta > 0 {
		if next := indexRune(text[cur:], '\n'); next >= 0 {
			nextStart := cur + next + 1
			nextEnd := len(text)
			if e := indexRune(text[nextStart:], '\n'); e >= 0 {
				nextEnd = nextStart + e
			}
			moveEditCursor(tm, cur, min(nextStart+col, nextEnd))
			return true
		}
	}
	return a.outlineEditSpill(tm, meta, delta)
}

// outlineEditEdge reports which way cmd would leave the edit: -1 when a
// backward motion sits on the first character, +1 when a forward motion sits
// past the last, 0 when the motion stays inside the task.
func outlineEditEdge(ed *tree.EditState, cmd string) int {
	if ed == nil {
		return 0
	}
	cur, n := ed.Cursor(), len([]rune(ed.Value()))
	switch cmd {
	case input.CmdCharLeft, input.CmdWordLeft, input.CmdLineStart:
		if cur <= 0 {
			return -1
		}
	case input.CmdCharRight, input.CmdWordRight, input.CmdLineEnd:
		if cur >= n {
			return 1
		}
	}
	return 0
}

// outlineEditSpill saves the active edit and starts editing the task drawn
// before (dir < 0, cursor at its end) or after it (dir > 0, cursor at its
// start). At the first or last task it does nothing and reports false.
func (a *App) outlineEditSpill(tm *tree.Model, meta *treeEditMeta, dir int) bool {
	ed := tm.Edit()
	if ed == nil {
		return false
	}
	anchor, landOnAnchor := spillAnchor(ed, dir)
	if a.outlineEditNeighbor(tm, ed, dir, landOnAnchor) == "" {
		return false
	}
	at := spillEdit{kind: meta.kind, treeID: a.editTreeID(meta), isWork: meta.isWorkTree, ret: meta.returnMode}
	if _, ok := a.runOutlineEditCommitOrFeatures(); !ok {
		return false
	}
	if anchor != "" {
		revealTreeRecord(tm, anchor)
	}
	target := tm.SelectedID
	if !landOnAnchor {
		target = neighborRecordRow(tm, tm.SelectedID, dir)
	}
	a.startSpillEdit(tm, at, target, dir)
	return true
}

// spillEdit is where a spill goes on editing once the edit is saved.
type spillEdit struct {
	kind, treeID, ret string
	isWork            bool
}

// spillAnchor reads an empty draft: saving it makes nothing, so the spill
// starts from its anchor; up from a draft below its anchor (down from one
// above) lands on the anchor itself.
func spillAnchor(ed *tree.EditState, dir int) (anchor string, landOnAnchor bool) {
	if ed.Kind == tree.EditRename || strings.TrimSpace(ed.Value()) != "" {
		return "", false
	}
	landOnAnchor = (dir < 0 && ed.Kind == tree.EditAddBelow) || (dir > 0 && ed.Kind == tree.EditAddAbove)
	return draftAnchor(ed), landOnAnchor
}

// startSpillEdit edits target (cursor at its end going back, at its start
// going on); when target cannot be edited it edits the task the motion came
// from again.
func (a *App) startSpillEdit(tm *tree.Model, at spillEdit, target string, dir int) {
	if target != "" && revealTreeRecord(tm, target) && a.runTreeStartEdit(tm, at.kind, at.treeID, at.isWork, at.ret, dir < 0) {
		return
	}
	a.runTreeStartEdit(tm, at.kind, at.treeID, at.isWork, at.ret, dir > 0)
}

// outlineEditNeighbor is the record row a spill would land on, judged before
// the edit is saved, or "" when the edit is at the first or last task.
func (a *App) outlineEditNeighbor(tm *tree.Model, ed *tree.EditState, dir int, landOnAnchor bool) string {
	if landOnAnchor {
		return ed.TargetID
	}
	from := ed.TargetID
	if ed.Kind != tree.EditRename {
		// The draft row stands between its anchor and the anchor's neighbor.
		if (dir < 0 && ed.Kind == tree.EditAddBelow) || (dir > 0 && ed.Kind == tree.EditAddAbove) {
			return ed.TargetID
		}
	}
	return neighborRecordRow(tm, from, dir)
}

// neighborRecordRow is the record row drawn just before (dir < 0) or after
// (dir > 0) the row id, skipping drafts, group headers and virtual rows.
func neighborRecordRow(tm *tree.Model, id string, dir int) string {
	rows := tm.Flatten()
	at := -1
	for i, r := range rows {
		if !r.Draft && r.ID == id {
			at = i
			break
		}
	}
	if at < 0 {
		return ""
	}
	for i := at + dir; i >= 0 && i < len(rows); i += dir {
		r := rows[i]
		if r.Draft || isQueryGroupNode(r.Node) || isVirtualWorkRow(r.Node) || isThreadNoteRow(r) {
			continue
		}
		return r.ID
	}
	return ""
}

// returnFromEmptyDraft removes an empty new task and edits the task it was
// made from again, cursor at its end. It reports false (and changes
// nothing) unless the edit is an empty draft with an anchor that is still
// drawn.
func (a *App) returnFromEmptyDraft(tm *tree.Model, meta *treeEditMeta) bool {
	if !a.settingBoolOr(SetOutlineBackspaceRemovesEmptyNew, true) {
		return false
	}
	ed := tm.Edit()
	if ed == nil || ed.Kind == tree.EditRename || ed.Value() != "" {
		return false
	}
	anchor := draftAnchor(ed)
	if anchor == "" {
		return false
	}
	kind, treeID, isWork, ret := meta.kind, a.editTreeID(meta), meta.isWorkTree, meta.returnMode
	tm.CancelEdit()
	a.trees.editMeta = nil
	a.resetOutlineSuggest()
	if !revealTreeRecord(tm, anchor) || !a.runTreeStartEdit(tm, kind, treeID, isWork, ret, true) {
		a.say("removed empty new item")
	}
	return true
}

// draftAnchor is the task an add draft was made from: the row it was added
// below or above, else the parent it was added into.
func draftAnchor(ed *tree.EditState) string {
	if ed == nil || ed.Kind == tree.EditRename {
		return ""
	}
	if ed.TargetID != "" {
		return ed.TargetID
	}
	if ed.AfterID != "" {
		return ed.AfterID
	}
	if ed.BeforeID != "" {
		return ed.BeforeID
	}
	return ed.ParentID
}

func (a *App) outlineEditSpillEnabled() bool {
	return a.settingBoolOr(SetOutlineEditSpill, true)
}

// moveEditCursor moves the inline edit's cursor from cur to want with
// character motions.
func moveEditCursor(tm *tree.Model, cur, want int) {
	cmd := input.CmdCharRight
	steps := want - cur
	if steps < 0 {
		cmd, steps = input.CmdCharLeft, -steps
	}
	for range steps {
		tm.HandleEditCommand(core.Command{ID: cmd})
	}
}

func lastIndexRune(rs []rune, r rune) int {
	for i := len(rs) - 1; i >= 0; i-- {
		if rs[i] == r {
			return i
		}
	}
	return -1
}

func indexRune(rs []rune, r rune) int {
	for i, x := range rs {
		if x == r {
			return i
		}
	}
	return -1
}
