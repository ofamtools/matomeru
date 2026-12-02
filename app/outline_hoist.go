package app

import (
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/tree"
)

func (a *App) cleanSlateStateFor(kind, treeID string, create bool) *cleanSlateState {
	if a.trees == nil {
		return nil
	}
	if treeID == featuresOutlineTree {
		return &a.trees.featuresOutlineState().cleanSlate
	}
	if treeID == featuresCaptureTree {
		return &a.trees.featuresCleanSlate
	}
	if a.isIndexTable(treeID) {
		if a.trees.indexCleanSlate == nil {
			if !create {
				return nil
			}
			a.trees.indexCleanSlate = map[string]*cleanSlateState{}
		}
		cs := a.trees.indexCleanSlate[treeID]
		if cs == nil && create {
			cs = &cleanSlateState{}
			a.trees.indexCleanSlate[treeID] = cs
		}
		return cs
	}
	return &a.trees.outlineCleanSlate
}

// filterCleanSlateNode drops the children a clean slate hides, at any depth:
// hidden maps a node ID to the child IDs that were there before the slate was
// anchored on it.
func filterCleanSlateNode(nd data.TreeNode, hidden map[string]map[string]bool) data.TreeNode {
	if len(hidden) == 0 || len(nd.Children) == 0 {
		return nd
	}
	drop := hidden[nd.Record.ID]
	kids := make([]data.TreeNode, 0, len(nd.Children))
	for _, ch := range nd.Children {
		if !drop[ch.Record.ID] {
			kids = append(kids, filterCleanSlateNode(ch, hidden))
		}
	}
	nd.Children = kids
	return nd
}

// visibleTreeRoots are the top-level nodes an outline shows: the clean
// slate's roots when one is active, else every root the focus priority
// filter keeps.
func (a *App) visibleTreeRoots(all []data.TreeNode, cs *cleanSlateState, kind string) []data.TreeNode {
	if cs == nil {
		return a.focusOutlineRoots(all, kind)
	}
	filtered := make([]data.TreeNode, 0, len(cs.roots))
	for _, nd := range all {
		if cs.roots[nd.Record.ID] {
			filtered = append(filtered, filterCleanSlateNode(nd, cs.hiddenChildren))
		}
	}
	return filtered
}

// includeHoistedRoot ensures that when a tree is explicitly hoisted onto a
// top-level root (such as the Daily outline), that root remains present even if
// focus or project-scope filters narrow the default root set.
func includeHoistedRoot(roots, all []data.TreeNode, tm *tree.Model) []data.TreeNode {
	if tm == nil || len(tm.HoistStack) == 0 {
		return roots
	}
	want := tm.HoistStack[0]
	for _, nd := range roots {
		if nd.Record.ID == want {
			return roots
		}
	}
	for _, nd := range all {
		if nd.Record.ID == want {
			out := make([]data.TreeNode, 0, len(roots)+1)
			out = append(out, roots...)
			return append(out, nd)
		}
	}
	return roots
}

func treeHoistRootKey(tm *tree.Model) string {
	if tm == nil || len(tm.HoistStack) == 0 {
		return ""
	}
	return "|hoistRoot:" + tm.HoistStack[0]
}

func (a *App) activeCleanSlate(kind, treeID string) *cleanSlateState {
	cs := a.cleanSlateStateFor(kind, treeID, false)
	if cs == nil || !cs.active {
		return nil
	}
	return cs
}

func (a *App) isCleanSlateActive(kind, treeID string) bool {
	return a.activeCleanSlate(kind, treeID) != nil
}

func (a *App) addCleanSlateRoot(kind, treeID, id string) {
	if id == "" {
		return
	}
	if cs := a.activeCleanSlate(kind, treeID); cs != nil {
		if cs.roots == nil {
			cs.roots = map[string]bool{}
		}
		cs.roots[id] = true
	}
}

func (a *App) clearCleanSlate(kind, treeID string) {
	if cs := a.cleanSlateStateFor(kind, treeID, false); cs != nil {
		cs.active = false
		cs.roots = nil
		cs.hiddenChildren = nil
	}
}

func (a *App) exitCleanSlate(tm *tree.Model, kind, treeID string, isWork bool) bool {
	if !a.isCleanSlateActive(kind, treeID) {
		return false
	}
	focusID := ""
	if tm != nil {
		focusID = tm.SelectedID
	}
	a.clearCleanSlate(kind, treeID)
	if tm != nil {
		a.syncTreeModel(tm, kind, treeID)
		if focusID != "" {
			revealTreeRecord(tm, focusID)
			a.saveTreeFolded(kind, treeID, tm)
		}
		if isWork {
			a.syncIndexTreeToTable(treeID, kind, tm)
		}
	}
	return true
}

func (a *App) outlineCleanSlateFeatures(s core.State) core.StepResult {
	if !a.featuresCaptureDockedEnabled() && a.featuresOutlineEnabled() {
		return a.featuresOutlineCleanSlate(s)
	}
	wid := a.ensureFeaturesWishlistTask()
	if wid == "" {
		return core.Next(s)
	}
	if !a.featuresCaptureDockedEnabled() {
		tm := a.trees.outlineModel()
		cs := a.cleanSlateStateFor(data.KindTask, outlineTree, true)
		cs.active = true
		cs.roots = map[string]bool{wid: true}
		tm.HoistStack = []string{wid}
		tm.SelectedID = wid
		a.runTreeStartAdd(tm, data.KindTask, outlineTree, false, ModeOutline, false)
		a.say("clean slate · type thought · enter adds next · tab indents · esc exits edit")
		return core.Next(a.pushModal(s, a.newOutlineModal()))
	}
	tm := a.trees.projectModel(wid)
	s = withFocus(s, featuresCaptureTree)
	hidden := map[string]bool{}
	if allNodes, err := a.recordTreeNodes(data.KindTask); err == nil {
		if wNode, ok := findProjectTreeNode(allNodes, wid); ok {
			for _, ch := range wNode.Children {
				hidden[ch.Record.ID] = true
			}
		}
	}
	tm.HoistStack = []string{wid}
	cs := a.cleanSlateStateFor(data.KindTask, featuresCaptureTree, true)
	cs.active = true
	cs.roots = hidden
	a.runTreeStartAdd(tm, data.KindTask, featuresCaptureTree, false, ModeNormal, false)
	a.say("clean slate · type thought · enter adds next · tab indents · esc exits edit")
	return core.Next(withMode(s, ModeOutlineEdit))
}

// outlineCleanSlate opens an instant zero-noise canvas: activates a per-tree
// clean-slate root filter hiding prior outlines without modifying or hoisting
// them, and starts an inline root draft at depth 0 ready to type immediately.
func (a *App) outlineCleanSlate(s core.State, _ core.Command) core.StepResult {
	if a.trees.editing() {
		a.runOutlineEditCancel()
	}

	switch {
	case s.ActivePage == SpaceFeatures && a.Modal() == "":
		return a.outlineCleanSlateFeatures(s)
	case a.Modal() != "outline" && a.inIndexTree(s):
		treeID, kind, _ := a.indexTree(s)
		tm := a.trees.indexModel(treeID)
		tm.ClearHoist()
		cs := a.cleanSlateStateFor(kind, treeID, true)
		cs.active = true
		cs.roots = map[string]bool{}
		a.runTreeStartAdd(tm, kind, treeID, true, ModeNormal, false)
		a.say("clean slate · type title · enter adds next · tab indents · esc exits edit")
		return core.Next(withMode(s, ModeOutlineEdit))
	}
	// The Outline: pick the project the slate starts in, else a blank canvas.
	if res, ok := a.cleanSlateProjectPick(s); ok {
		return res
	}
	return core.Next(a.startOutlineCleanSlate(s, nil))
}

func (a *App) outlineCleanSlateExit(s core.State, c core.Command) core.StepResult {
	if a.Modal() == "outline" {
		return a.handleModal(s, c)
	}
	ts, _ := a.treeTargetState(s) // the focused tree, else the page's
	tm, kind, treeID, isWork, ok := a.activeTree(ts)
	if !ok {
		return core.Next(s)
	}
	if a.exitCleanSlate(tm, kind, treeID, isWork) {
		a.say("returned to full tree")
	} else {
		a.say("already at full tree")
	}
	return core.Next(s)
}
