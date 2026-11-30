package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

// separateWorkNavForTest pins ui.unifiedWorkNav off for a test of the
// separate Tasks, Lanes, Queues and Threads entries (the opt-out layout).
func separateWorkNavForTest(a *App) {
	a.cfg.userSettings[SetUnifiedWorkNav] = false
	a.reloadSettings()
	a.applySettings()
}

func navDefKeys(defs []projectNavDef) string {
	keys := make([]string, len(defs))
	for i, d := range defs {
		keys[i] = d.Key
	}
	return strings.Join(keys, ",")
}

func TestUnifyWorkNavDefs(t *testing.T) {
	on := unifyWorkNavDefs(defaultProjectNavSections, true)
	if got, want := navDefKeys(on), "home,panes,work,pages,documents,context,pinned,worktrees,prs,signals,notes,questions,commands"; got != want {
		t.Errorf("unified nav = %s, want %s", got, want)
	}
	if on[2].Label != "Work" || on[2].Group != "Core" {
		t.Errorf("work entry = %+v, want label Work in the Tasks group", on[2])
	}
	off := unifyWorkNavDefs(defaultProjectNavSections, false)
	if navDefKeys(off) != navDefKeys(defaultProjectNavSections) {
		t.Errorf("nav with the setting off = %s, want it unchanged", navDefKeys(off))
	}
	// Without Tasks listed, Work stands where the first replaced section stood.
	custom := []projectNavDef{{Key: "home"}, {Key: "queues", Group: "Workspace"}, {Key: "notes"}, {Key: "lanes"}}
	if got := unifyWorkNavDefs(custom, true); navDefKeys(got) != "home,work,notes" || got[1].Group != "Workspace" {
		t.Errorf("custom unified nav = %+v", got)
	}
}

func TestRouteWorkSectionKey(t *testing.T) {
	cases := []struct {
		unified             bool
		key, cur, sec, view string
	}{
		{true, "tasks", WorkViewQueue, projectWorkSection, WorkViewOutline},
		{true, "queues", WorkViewOutline, projectWorkSection, WorkViewQueue},
		{true, "lanes", WorkViewOutline, projectWorkSection, WorkViewLanes},
		{true, "threads", WorkViewOutline, projectWorkSection, WorkViewThreads},
		{true, "work", WorkViewActive, projectWorkSection, WorkViewActive},
		{true, "notes", WorkViewActive, "notes", WorkViewActive},
		{false, "queues", WorkViewOutline, "queues", WorkViewOutline},
		{false, "work", WorkViewQueue, "queues", WorkViewQueue},
		{false, "work", WorkViewActive, "tasks", WorkViewActive},
	}
	for _, c := range cases {
		if sec, view := routeWorkSectionKey(c.unified, c.key, c.cur); sec != c.sec || view != c.view {
			t.Errorf("route(unified=%v, %q, view %q) = %q/%q, want %q/%q", c.unified, c.key, c.cur, sec, view, c.sec, c.view)
		}
	}
}

func workTreeLabels(t *testing.T, node ui.ViewNode) string {
	t.Helper()
	treeNode := node.Find(projectOutlineTree)
	if treeNode == nil {
		t.Fatalf("no outline tree in %s", node.ID)
	}
	uiNodes, _ := treeNode.Props["nodes"].([]ui.TreeNode)
	var labels []string
	collectUITreeLabels(uiNodes, &labels)
	return strings.Join(labels, " | ")
}

func TestProjectWorkSectionViewsGroupingAndRouting(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	seed := core.Actor{Kind: "system", ID: "seed"}
	create := func(kind, id string, fields map[string]any) *data.Record {
		t.Helper()
		rec, _, err := store.Create(data.CreateInput{Kind: kind, ID: id, Fields: fields}, seed)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	proj := create(data.KindTask, "proj-work", map[string]any{"title": "Work Project", "workStatus": "todo", "order": int64(1)})
	nav := create(data.KindTask, "t-nav", map[string]any{"title": "Unify the nav", "parent": proj.Ref(), "workStatus": "todo", "order": int64(1)})
	create(data.KindTask, "t-loose", map[string]any{"title": "Loose end", "parent": proj.Ref(), "workStatus": "todo", "order": int64(2)})
	create(data.KindTask, "t-busy", map[string]any{"title": "Busy item", "parent": proj.Ref(), "workStatus": "todo", "order": int64(3)})
	feature := create(data.KindConcept, "c-tabs", map[string]any{"title": "Tab strip", data.FieldConceptKind: data.ConceptKindFeature, data.FieldConceptTargetKind: "views"})
	if _, _, err := store.Relate(data.RelateInput{From: nav.Ref(), Kind: data.RelFeature, To: feature.Ref()}, seed); err != nil {
		t.Fatal(err)
	}
	create(data.KindLane, "l-busy", map[string]any{"title": "Busy lane", "laneStatus": "running", "task": core.Ref{Kind: data.KindTask, ID: "t-busy"}})

	a, err := New(store, Options{Now: func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) }, FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	s := a.State()
	pc := a.projectCtrl()
	ref := proj.Ref()
	ws := a.collectProjectWorkspaceData("Work Project", &ref)

	// Nav: one Work entry replaces the four; the old keys route to it.
	if keys := navDefKeys(a.projectNavSectionDefs()); !strings.Contains(keys, "work") || strings.Contains(keys, "tasks") || strings.Contains(keys, "queues") {
		t.Fatalf("unified nav = %s", keys)
	}
	pc.setSection(proj.ID, projectQueueSection)
	if sec := pc.activeSection(proj.ID); sec != projectWorkSection || a.workView(proj.ID) != WorkViewQueue {
		t.Fatalf("section queues resolved to %q view %q, want work/queue", sec, a.workView(proj.ID))
	}

	// Queue view: the existing queue body under the tab strip.
	queue := a.projectSectionWork(s, ws)
	if queue.Find(views.QueuePageID) == nil || queue.Facts["workView"] != WorkViewQueue {
		t.Fatalf("queue view missing the queue page: facts %v", queue.Facts)
	}

	// Outline view, default grouping: Domain › Feature headers plus Unsorted.
	a.setWorkView(proj.ID, WorkViewOutline)
	outline := a.projectSectionWork(s, ws)
	labels := workTreeLabels(t, outline)
	for _, want := range []string{"views", "Tab strip", "Unify the nav", "Unsorted", "Loose end"} {
		if !strings.Contains(labels, want) {
			t.Errorf("grouped outline labels %q missing %q", labels, want)
		}
	}
	if outline.Facts["workGrouped"] != true || outline.Facts["workGrouping"] != WorkGroupingDomainFeature {
		t.Errorf("outline facts = %v", outline.Facts)
	}

	// Project tree grouping: the outline exactly as it was, no headers.
	a.setWorkGrouping(proj.ID, WorkGroupingProjectTree)
	plain := a.projectSectionWork(s, ws)
	if labels := workTreeLabels(t, plain); strings.Contains(labels, "Unsorted") || !strings.Contains(labels, "Loose end") || plain.Facts["workGrouped"] != false {
		t.Errorf("project tree labels %q facts %v, want no group headers", labels, plain.Facts)
	}

	// Active view: only the item with a running lane.
	a.setWorkView(proj.ID, WorkViewActive)
	active := a.projectSectionWork(s, ws)
	if labels := workTreeLabels(t, active); !strings.Contains(labels, "Busy item") || strings.Contains(labels, "Loose end") || strings.Contains(labels, "Unify the nav") {
		t.Errorf("active view labels %q, want only the item with a running lane", labels)
	}

	// A line typed inside a feature group lands under the project and joins
	// the feature; nothing is parented to a header.
	tm := a.trees.projectModel(proj.ID)
	res := tree.EditResult{ParentID: "workgroup:feature:c-tabs", AfterID: "t-nav"}
	group := a.workGroupAddTarget(tm, &res)
	if res.ParentID != proj.ID || res.AfterID != "t-nav" || group.FeatureID != "c-tabs" {
		t.Fatalf("add target = %+v group %+v, want the project as parent and the feature kept", res, group)
	}
	added := create(data.KindTask, "t-added", map[string]any{"title": "Added in group", "parent": proj.Ref()})
	a.workGroupAdopt(added, group)
	if features, err := data.FeaturesOf(store, added.Ref()); err != nil || len(features) != 1 || features[0].ID != "c-tabs" {
		t.Errorf("features of the added item = %v (%v), want the group's feature", features, err)
	}

	// Opt-out: the separate entries and their keys come back untouched.
	separateWorkNavForTest(a)
	if navDefKeys(a.projectNavSectionDefs()) != navDefKeys(a.projectNavConfiguredSectionDefs()) {
		t.Errorf("nav with the setting off = %s", navDefKeys(a.projectNavSectionDefs()))
	}
	pc.setSection(proj.ID, projectQueueSection)
	if sec := pc.activeSection(proj.ID); sec != projectQueueSection {
		t.Errorf("section with the setting off = %q, want queues", sec)
	}
	a.invalidateWorkOutline()
	if labels := workTreeLabels(t, a.buildProjectSectionBody(s, ws, "tasks")); strings.Contains(labels, "Unsorted") || !slices.Contains(strings.Split(labels, " | "), "Loose end") {
		t.Errorf("outline with the setting off = %q, want the plain project tree", labels)
	}
}

// The Work keys through the real keymap: an old section key opens Work, alt+v
// cycles the views, b cycles the grouping, and a line added inside a group
// keeps a real parent.
func TestProjectWorkSectionKeys(t *testing.T) {
	a, d := demo(t)
	proj, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Work Keys Project"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	child, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Child", "parent": proj.Ref()}}, User)
	if err != nil {
		t.Fatal(err)
	}
	feature, _, err := a.Store.Create(data.CreateInput{Kind: data.KindConcept, Fields: map[string]any{"title": "Keys feature"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Store.Relate(data.RelateInput{From: child.Ref(), Kind: data.RelFeature, To: feature.Ref()}, User); err != nil {
		t.Fatal(err)
	}
	pc := a.projectCtrl()
	pc.openTabs = append(pc.openTabs, proj.ID)
	d.Keys("4")
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectSectionSelect, Args: map[string]any{"section": "tasks"}, Actor: User}})
	if sec := pc.activeSection(proj.ID); sec != projectWorkSection || a.Focus() != projectOutlineTree {
		t.Fatalf("select tasks: section %q focus %q, want work with the outline focused", sec, a.Focus())
	}
	tm := a.trees.projectModel(proj.ID)
	if row, ok := tm.Focused(); !ok || row.ID != child.ID {
		t.Fatalf("outline opened on %q, want the first item %q", row.ID, child.ID)
	}

	for _, want := range []string{WorkViewQueue, WorkViewActive, WorkViewLanes, WorkViewThreads, WorkViewOutline} {
		d.Keys("alt+v")
		if got := a.workView(proj.ID); got != want {
			t.Fatalf("alt+v: view %q, want %q (status %q, focus %q)", got, want, a.Status(), a.Focus())
		}
	}
	if a.Focus() != projectOutlineTree {
		t.Fatalf("back on the outline view focus = %q", a.Focus())
	}

	tm.SelectedID = child.ID
	a.viewMemo.gen++
	_ = d.Frame()
	d.Keys("o")
	d.Type("Typed in a group")
	d.Keys("enter")
	added, err := a.Store.Query(data.Query{Kind: data.KindTask, Query: "Typed in a group"})
	if err != nil || len(added.Items) != 1 {
		t.Fatalf("items added in the feature group = %d (%v, status %q)", len(added.Items), err, a.Status())
	}
	if parent, ok := added.Items[0].RefField("parent"); !ok || parent.ID != proj.ID {
		t.Fatalf("added item parent = %+v, want the project", parent)
	}
	if features, err := data.FeaturesOf(a.Store, added.Items[0].Ref()); err != nil || len(features) != 1 || features[0].ID != feature.ID {
		t.Fatalf("added item features = %v (%v), want the group it was typed in", features, err)
	}
	d.Keys("esc")

	// A header is not a record: the edit keys are not offered on it.
	tm.SelectedID = "workgroup:feature:" + feature.ID
	a.viewMemo.gen++
	_ = d.Frame()
	if row, ok := tm.Focused(); !ok || row.Node.Facts["workGroup"] != true {
		t.Fatalf("focused row = %+v, want the feature header", row.Node)
	}
	if mode := a.Engine.Mode(a.State()); mode != ModeNormal {
		t.Fatalf("mode before i = %q, want normal", mode)
	}
	d.Keys("i")
	if mode := a.Engine.Mode(a.State()); mode == ModeOutlineEdit {
		t.Fatalf("i on a group header started an inline edit")
	}
	tm.SelectedID = child.ID
	a.viewMemo.gen++
	_ = d.Frame()

	d.Keys("b")
	if got := a.workGrouping(proj.ID); got != WorkGroupingProjectTree {
		t.Fatalf("b: grouping %q, want %q (status %q)", got, WorkGroupingProjectTree, a.Status())
	}
}
