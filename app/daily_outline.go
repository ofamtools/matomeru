package app

import (
	"fmt"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/tree"
)

const (
	// DefaultDailyOutlineProjectTitle is the fixed top-level project task that
	// holds per-day YYYYMMDD outline subtasks.
	DefaultDailyOutlineProjectTitle = "Daily"
	// DefaultDailyOutlineDateFormat is the Go time layout used for daily
	// subtask titles under the fixed Daily project (YYYYMMDD).
	DefaultDailyOutlineDateFormat = "20060102"
)

func cmdBoolArg(c core.Command, name string) bool {
	if c.Args == nil {
		return false
	}
	switch v := c.Args[name].(type) {
	case bool:
		return v
	case string:
		s := strings.ToLower(strings.TrimSpace(v))
		return s == "true" || s == "1" || s == "yes"
	default:
		return false
	}
}

func (a *App) dailyOutlineEnabled() bool {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return true
	}
	return a.cfg.Settings.Bool(SetDailyOutlineEnabled, true)
}

func (a *App) dailyOutlineProjectTitle() string {
	if a != nil && a.cfg != nil && a.cfg.Settings != nil {
		if title := strings.TrimSpace(a.cfg.Settings.String(SetDailyOutlineProjectTitle, DefaultDailyOutlineProjectTitle)); title != "" {
			return title
		}
	}
	return DefaultDailyOutlineProjectTitle
}

func (a *App) dailyOutlineDateFormat() string {
	if a != nil && a.cfg != nil && a.cfg.Settings != nil {
		if layout := strings.TrimSpace(a.cfg.Settings.String(SetDailyOutlineDateFormat, DefaultDailyOutlineDateFormat)); layout != "" {
			return layout
		}
	}
	return DefaultDailyOutlineDateFormat
}

func (a *App) findDailyOutlineRoot(title string) *data.Record {
	if a == nil || a.Store == nil {
		return nil
	}
	want := strings.ToLower(strings.TrimSpace(title))
	if want == "" {
		return nil
	}
	res, err := a.Store.Query(data.Query{Kind: data.KindTask})
	if err != nil {
		return nil
	}
	for i := range res.Items {
		rec := &res.Items[i]
		if _, hasParent := rec.RefField("parent"); hasParent {
			continue
		}
		if strings.ToLower(strings.TrimSpace(rec.Text("title"))) == want {
			return rec
		}
	}
	return nil
}

func (a *App) ensureDailyOutlineRoot() (*data.Record, error) {
	title := a.dailyOutlineProjectTitle()
	if existing := a.findDailyOutlineRoot(title); existing != nil {
		return existing, nil
	}
	if a == nil || a.Store == nil {
		return nil, fmt.Errorf("store unavailable")
	}
	rec, _, err := a.Store.Create(data.CreateInput{
		Kind: data.KindTask,
		Fields: map[string]any{
			"title":       title,
			"description": "Daily outlines organized by date (YYYYMMDD).",
			"workStatus":  "active",
		},
	}, User)
	return rec, err
}

func (a *App) findDailyOutlineDateTask(parentID, dateTitle string) *data.Record {
	if a == nil || a.Store == nil || parentID == "" {
		return nil
	}
	want := strings.ToLower(strings.TrimSpace(dateTitle))
	if want == "" {
		return nil
	}
	res, err := a.Store.Query(data.Query{Kind: data.KindTask})
	if err != nil {
		return nil
	}
	for i := range res.Items {
		rec := &res.Items[i]
		parent, hasParent := rec.RefField("parent")
		if !hasParent || parent.ID != parentID {
			continue
		}
		if strings.ToLower(strings.TrimSpace(rec.Text("title"))) == want {
			return rec
		}
	}
	return nil
}

// EnsureDailyOutlineDateTask ensures the fixed Daily root project and the
// requested day's YYYYMMDD subtask exist, returning both records.
func (a *App) EnsureDailyOutlineDateTask(dateOverride string) (*data.Record, *data.Record, error) {
	root, err := a.ensureDailyOutlineRoot()
	if err != nil || root == nil {
		return nil, nil, err
	}
	dateTitle := strings.TrimSpace(dateOverride)
	if dateTitle == "" {
		dateTitle = a.now().Format(a.dailyOutlineDateFormat())
	}
	if existing := a.findDailyOutlineDateTask(root.ID, dateTitle); existing != nil {
		return root, existing, nil
	}
	day, _, err := a.Store.Create(data.CreateInput{
		Kind: data.KindTask,
		Fields: map[string]any{
			"title":      dateTitle,
			"parent":     root.Ref(),
			"workStatus": "active",
		},
	}, User)
	return root, day, err
}

func firstChildIDOfTreeNode(nodes []tree.Node, id string) string {
	for _, nd := range nodes {
		if nd.ID == id {
			if len(nd.Children) > 0 {
				return nd.Children[0].ID
			}
			return ""
		}
		if childID := firstChildIDOfTreeNode(nd.Children, id); childID != "" {
			return childID
		}
	}
	return ""
}

func (a *App) unfoldOutlineIDs(tm *tree.Model, ids ...string) {
	if a.trees.folded[data.KindTask] == nil {
		a.trees.folded[data.KindTask] = map[string]bool{}
	}
	if tm.Folded == nil {
		tm.Folded = map[string]bool{}
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		delete(a.trees.folded[data.KindTask], id)
		delete(tm.Folded, id)
	}
}

func (a *App) outlineOpen(s core.State, c core.Command, focusTaskID string) core.StepResult {
	if cmdBoolArg(c, "daily") || strings.TrimSpace(c.Arg("date")) != "" {
		return a.openDailyOutline(s, c)
	}
	tm := a.trees.outlineModel()
	a.syncTreeModel(tm, data.KindTask, outlineTree)
	if focusTaskID != "" {
		revealTreeRecord(tm, focusTaskID)
		a.trees.folded[data.KindTask] = tm.Folded
	}
	if a.activeOutline() != nil {
		return core.Next(s)
	}
	return core.Next(a.pushModal(s, a.newOutlineModal()))
}

func (a *App) openDailyOutline(s core.State, c core.Command) core.StepResult {
	if !a.dailyOutlineEnabled() {
		a.say("daily outline is disabled (dailyOutline.enabled = false)")
		return core.Next(s)
	}
	root, day, err := a.EnsureDailyOutlineDateTask(c.Arg("date"))
	if err != nil || root == nil || day == nil {
		a.fail("daily outline", err)
		return core.Next(s)
	}
	tm := a.trees.outlineModel()
	a.clearCleanSlate(data.KindTask, outlineTree)
	tm.Filter("", "")
	tm.HoistStack = []string{root.ID, day.ID}
	delete(a.trees.syncCache, tm)
	a.syncTreeModel(tm, data.KindTask, outlineTree)
	a.unfoldOutlineIDs(tm, root.ID, day.ID)
	tm.HoistStack = []string{root.ID, day.ID}
	if childID := firstChildIDOfTreeNode(tm.Nodes, day.ID); childID != "" {
		tm.SelectedID = childID
	} else {
		tm.SelectedID = day.ID
	}
	tm.Clamp()
	a.saveTreeFolded(data.KindTask, outlineTree, tm)
	a.say("%s › %s · o add · enter edit · - all days · q close", root.Text("title"), day.Text("title"))
	if a.activeOutline() != nil {
		return core.Next(s)
	}
	return core.Next(a.pushModal(s, a.newOutlineModal()))
}
