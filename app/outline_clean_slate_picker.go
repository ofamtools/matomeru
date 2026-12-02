package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
	"ofam.dev/ochazuke/widgets/tree"
)

const (
	cleanSlatePickerID       = "outline.clean_slate.projects"
	cleanSlatePickBlankID    = "outline.clean_slate.blank"
	cleanSlatePickHerePrefix = "here."
)

// cleanSlatePickEntry is what a row of the clean-slate picker starts: the IDs
// from a top-level project down to the item the slate is rooted at. An empty
// path is the unanchored blank canvas.
type cleanSlatePickEntry struct {
	path []string
}

func (a *App) cleanSlateProjectPickerEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetOutlineCleanSlateProjectPicker, true)
}

func cleanSlatePickerBindings() []core.Binding {
	return nestedPickerBindings(cleanSlatePickerID, "drill into project", "back to projects")
}

// cleanSlateProjectPick opens the nested picker the Outline clean slate starts
// from: Level 1 lists the projects (enter roots the slate at one; l / tab
// drills into it), Level 2 lists that project's items. It reports false, and
// opens nothing, when the picker is switched off or there is no project yet.
func (a *App) cleanSlateProjectPick(s core.State) (core.StepResult, bool) {
	if !a.cleanSlateProjectPickerEnabled() {
		return core.StepResult{}, false
	}
	nodes, err := a.recordTreeNodes(data.KindTask)
	if err != nil || len(nodes) == 0 {
		return core.StepResult{}, false
	}
	byID := make(map[string]data.TreeNode, len(nodes))
	for _, nd := range nodes {
		byID[nd.Record.ID] = nd
	}
	m := a.newNestedPickerModal(nestedPickerSpec{
		id:        cleanSlatePickerID,
		scope:     cleanSlatePickerID,
		rootTitle: fmt.Sprintf("Clean Slate · start in project (%d)", len(nodes)),
		rootHint:  "filter projects · enter start here · l/tab drill into items",
		pageSize:  14,
		widthPct:  72,
		heightPct: 76,
		matchMode: a.matchMode(),
		nested:    true,
		rootItems: a.cleanSlateProjectItems(nodes),
		canDrill: func(it picker.Item) bool {
			return len(byID[it.ID].Children) > 0
		},
		loadLevel: func(it picker.Item) (string, string, []picker.Item, bool) {
			nd, ok := byID[it.ID]
			if !ok {
				return "", "", nil, false
			}
			return a.cleanSlateProjectLevel2(nd)
		},
		onConfirm: func(_ int, it picker.Item) modal.Result {
			entry, _ := it.Data.(cleanSlatePickEntry)
			a.afterModal(func(st core.State) core.State {
				return a.startOutlineCleanSlate(st, entry.path)
			})
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		},
	})
	a.say("clean slate · pick the project it starts in · esc cancels")
	return core.Next(a.pushModal(s, m)), true
}

func (a *App) cleanSlateProjectItems(nodes []data.TreeNode) []picker.Item {
	schema := a.schema(data.KindTask)
	styleOpts := a.styleOptions()
	items := make([]picker.Item, 0, len(nodes)+1)
	for _, nd := range nodes {
		rec := nd.Record
		ref := rec.Ref()
		title := nonEmptyTitle(views.Title(schema, rec), rec.ID)
		rs := views.ResolveRecordStyle(schema, rec, styleOpts)
		items = append(items, picker.Item{
			ID:       rec.ID,
			Title:    formatSectionPickerTitle(joinNonEmpty(" ", rs.Icon, title), len(nd.Children), len(nd.Children) > 0),
			Subtitle: clip(strings.TrimSpace(rec.Text("summary")), 52),
			Ref:      &ref,
			Badges:   views.StatusBadges(schema, rec),
			Keywords: []string{rec.ID, title, "project"},
			Data:     cleanSlatePickEntry{path: []string{rec.ID}},
		})
	}
	return append(items, picker.Item{
		ID:       cleanSlatePickBlankID,
		Title:    "No project",
		Subtitle: "blank canvas, not under any project",
		Badges:   []ui.Badge{{Text: "blank", Tone: "muted"}},
		Keywords: []string{"blank", "none", "no project", "unassociated"},
		Data:     cleanSlatePickEntry{},
	})
}

func (a *App) cleanSlateProjectLevel2(project data.TreeNode) (string, string, []picker.Item, bool) {
	schema := a.schema(data.KindTask)
	styleOpts := a.styleOptions()
	projTitle := nonEmptyTitle(views.Title(schema, project.Record), project.Record.ID)
	root := []string{project.Record.ID}
	items := []picker.Item{{
		ID:       cleanSlatePickHerePrefix + project.Record.ID,
		Title:    fmt.Sprintf("Start at %s", projTitle),
		Subtitle: "the project itself",
		Badges:   []ui.Badge{{Text: "project", Tone: "muted"}},
		Keywords: []string{"project", "top", projTitle},
		Data:     cleanSlatePickEntry{path: root},
	}}
	var walk func(ns []data.TreeNode, depth int, ancestors []string)
	walk = func(ns []data.TreeNode, depth int, ancestors []string) {
		for _, nd := range ns {
			rec := nd.Record
			ref := rec.Ref()
			title := nonEmptyTitle(views.Title(schema, rec), rec.ID)
			rs := views.ResolveRecordStyle(schema, rec, styleOpts)
			path := append(slices.Clone(ancestors), rec.ID)
			items = append(items, picker.Item{
				ID:       rec.ID,
				Title:    indentPickTitle(joinNonEmpty(" ", rs.Icon, title), depth),
				Subtitle: clip(strings.TrimSpace(rec.Text("summary")), 52),
				Ref:      &ref,
				Badges:   views.StatusBadges(schema, rec),
				Keywords: []string{rec.ID, title},
				Data:     cleanSlatePickEntry{path: path},
			})
			walk(nd.Children, depth+1, path)
		}
	}
	walk(project.Children, 0, root)
	if len(items) == 1 {
		return "", "", nil, false
	}
	title := fmt.Sprintf("Clean Slate · %s (%d) · h/backspace back", clip(projTitle, 28), len(items)-1)
	return title, "filter items · enter start here · h/backspace back", items, true
}

// startOutlineCleanSlate turns the Outline into a clean slate and starts an
// inline draft, opening the Outline when it is not already up. With a path the
// slate is rooted at its last item: only the path shows, the items that were
// already under it stay hidden, and the draft is that item's first new child.
func (a *App) startOutlineCleanSlate(s core.State, path []string) core.State {
	const kind, treeID = data.KindTask, outlineTree
	tm := a.trees.outlineModel()
	tm.ClearHoist()
	cs := a.cleanSlateStateFor(kind, treeID, true)
	cs.active = true
	cs.roots = map[string]bool{}
	cs.hiddenChildren = nil
	if len(path) == 0 {
		a.runTreeStartAdd(tm, kind, treeID, false, ModeOutline, false)
		a.say("clean slate · type title · enter adds next · tab indents · esc exits edit")
	} else {
		a.anchorCleanSlate(tm, cs, path)
	}
	if a.activeOutline() != nil {
		return withMode(s, ModeOutlineEdit)
	}
	return a.pushModal(s, a.newOutlineModal())
}

func (a *App) anchorCleanSlate(tm *tree.Model, cs *cleanSlateState, path []string) {
	const kind, treeID = data.KindTask, outlineTree
	all, _ := a.recordTreeNodes(kind)
	cs.roots[path[0]] = true
	cs.hiddenChildren = make(map[string]map[string]bool, len(path))
	for i, id := range path {
		kids, _ := findTreeChildren(all, id)
		hidden := make(map[string]bool, len(kids))
		for _, ch := range kids {
			if i+1 == len(path) || ch.Record.ID != path[i+1] {
				hidden[ch.Record.ID] = true
			}
		}
		cs.hiddenChildren[id] = hidden
	}
	target := path[len(path)-1]
	schema, _ := a.syncTreeModel(tm, kind, treeID)
	revealTreeRecord(tm, target)
	delete(tm.Folded, target)
	a.saveTreeFolded(kind, treeID, tm)
	tm.StartAdd(tree.EditAddChild, a.defaultEditPrefix(schema))
	a.trees.editMeta = &treeEditMeta{kind: kind, returnMode: ModeOutline, treeID: treeID}
	a.resetOutlineSuggest()
	a.say("clean slate in %s · type item · enter adds next · esc exits edit", a.title(core.Ref{Kind: kind, ID: target}))
}

// cleanSlateSyncKey fingerprints everything a clean slate filters by: its
// roots and, per anchored item, the children it hides. Re-anchoring on the
// same item after adding to it changes the hidden set but not the roots.
func cleanSlateSyncKey(cs *cleanSlateState) string {
	var b strings.Builder
	b.WriteString(sortedTrueKeys(cs.roots))
	for _, id := range slices.Sorted(maps.Keys(cs.hiddenChildren)) {
		b.WriteString("|" + id + ":" + sortedTrueKeys(cs.hiddenChildren[id]))
	}
	return b.String()
}
