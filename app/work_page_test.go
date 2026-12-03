package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

// workPageFixture is a project open on Portal -> Work -> Outline with one of
// every kind of row: a parent with a subtask, a raw item, an item in two
// features (so it has an "also here" alias) and an item a lane works on.
type workPageFixture struct {
	a                               *App
	d                               *Driver
	tm                              *tree.Model
	proj, parent, sub, raw, shared  *data.Record
	laned, lane, featureA, featureB *data.Record
}

func newWorkPageFixture(t *testing.T) workPageFixture {
	t.Helper()
	a, d := demo(t)
	create := func(kind string, fields map[string]any) *data.Record {
		t.Helper()
		rec, _, err := a.Store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	f := workPageFixture{a: a, d: d}
	f.proj = create(data.KindTask, map[string]any{"title": "Gutter Project"})
	f.parent = create(data.KindTask, map[string]any{"title": "Parent item", "parent": f.proj.Ref(), "order": int64(1)})
	f.sub = create(data.KindTask, map[string]any{"title": "Sub item", "parent": f.parent.Ref(), "order": int64(1)})
	f.raw = create(data.KindTask, map[string]any{"title": "Raw item", "parent": f.proj.Ref(), "order": int64(2), data.FieldReadiness: data.ReadinessRaw})
	f.shared = create(data.KindTask, map[string]any{"title": "Shared item", "parent": f.proj.Ref(), "order": int64(3)})
	f.laned = create(data.KindTask, map[string]any{"title": "Laned item", "parent": f.proj.Ref(), "order": int64(4)})
	f.lane = create(data.KindLane, map[string]any{"title": "Busy lane", "laneStatus": "running", "task": f.laned.Ref()})
	f.featureA = create(data.KindConcept, map[string]any{"title": "Feature A", data.FieldConceptKind: data.ConceptKindFeature})
	f.featureB = create(data.KindConcept, map[string]any{"title": "Feature B", data.FieldConceptKind: data.ConceptKindFeature})
	for _, feature := range []*data.Record{f.featureA, f.featureB} {
		if _, _, err := a.Store.Relate(data.RelateInput{From: f.shared.Ref(), Kind: data.RelFeature, To: feature.Ref()}, User); err != nil {
			t.Fatal(err)
		}
	}
	pc := a.projectCtrl()
	pc.openTabs = append(pc.openTabs, f.proj.ID)
	d.Keys("4")
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectSectionSelect, Args: map[string]any{"section": "tasks"}, Actor: User}})
	if sec := pc.activeSection(f.proj.ID); sec != projectWorkSection || a.Focus() != projectOutlineTree {
		t.Fatalf("fixture: section %q focus %q, want the Work outline", sec, a.Focus())
	}
	f.tm = a.trees.projectModel(f.proj.ID)
	return f
}

// focus puts the outline cursor on a row and redraws.
func (f workPageFixture) focus(t *testing.T, id string) tree.VisibleRow {
	t.Helper()
	f.tm.SelectedID = id
	f.a.viewMemo.gen++
	_ = f.d.Frame()
	row, ok := f.tm.Focused()
	if !ok || row.ID != id {
		t.Fatalf("focus %q landed on %q", id, row.ID)
	}
	return row
}

// patch writes straight to the store, as an agent or the CLI would, and lets
// the app notice.
func (f workPageFixture) patch(t *testing.T, rec *data.Record, fields map[string]any) {
	t.Helper()
	if _, _, err := f.a.Store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: fields}, User); err != nil {
		t.Fatal(err)
	}
	f.a.refreshStoreRev()
	f.resync()
}

// resync rebuilds the outline rows now, as the next store or settings
// change does in the running app.
func (f workPageFixture) resync() {
	clear(f.a.trees.syncCache)
	f.a.syncTreeModel(f.tm, data.KindTask, projectOutlineTree)
}

func (f workPageFixture) task(t *testing.T, rec *data.Record) data.Record {
	t.Helper()
	got, err := f.a.Store.Get(rec.Ref())
	if err != nil {
		t.Fatal(err)
	}
	return *got
}

func (f workPageFixture) aliasID(t *testing.T) string {
	t.Helper()
	id := ""
	walkTreeNodes(f.tm.Nodes, func(nd tree.Node) {
		if g, ok := data.ParseWorkGroupID(nd.ID); ok && g.Kind == data.WorkGroupAlias && g.ItemID == f.shared.ID {
			id = nd.ID
		}
	})
	if id == "" {
		t.Fatal("the shared item has no alias row")
	}
	return id
}

func walkTreeNodes(nodes []tree.Node, visit func(tree.Node)) {
	for _, nd := range nodes {
		visit(nd)
		walkTreeNodes(nd.Children, visit)
	}
}

// drawnGutter is the gutter of the row labelled label as the tree projects it
// for drawing, so it follows the fold state.
func drawnGutter(t *testing.T, tm *tree.Model, label string) string {
	t.Helper()
	nodes, _ := tm.View("t").Props["nodes"].([]ui.TreeNode)
	var find func([]ui.TreeNode) (string, bool)
	find = func(ns []ui.TreeNode) (string, bool) {
		for _, nd := range ns {
			if nd.Label == label {
				out := ""
				for _, cell := range nd.Gutters {
					out += cell.Glyph
				}
				return out, true
			}
			if got, ok := find(nd.Children); ok {
				return got, true
			}
		}
		return "", false
	}
	got, ok := find(nodes)
	if !ok {
		t.Fatalf("row %q is not drawn", label)
	}
	return got
}

// Every row of the Work outline (item, group header, alias, Extras row,
// inline note) reserves the same seven gutter cells (the flags group is starred, pinned, archived), and the subtasks cell
// follows the fold without the rows being rebuilt.
func TestWorkGutterFixedColumnsAndLiveFold(t *testing.T) {
	f := newWorkPageFixture(t)
	f.focus(t, f.laned.ID)
	f.d.Keys("t") // open the Extras drawer: a header row and a lane row
	_ = f.d.Frame()
	if f.tm.GutterCols != 7 || !f.tm.ShowGutter {
		t.Fatalf("model gutter: cols %d shown %v, want 7 columns", f.tm.GutterCols, f.tm.ShowGutter)
	}
	kinds := map[string]int{}
	walkTreeNodes(f.tm.Nodes, func(nd tree.Node) {
		if len(nd.Gutters) != 7 || nd.Gutter != "" {
			t.Errorf("row %q (%s) has %d gutter cells and legacy gutter %q, want exactly 7 and none", nd.ID, nd.Label, len(nd.Gutters), nd.Gutter)
			return
		}
		for i, cell := range nd.Gutters {
			if len([]rune(cell.Glyph)) != 1 {
				t.Errorf("row %q column %d glyph %q is not one cell", nd.ID, i, cell.Glyph)
			}
		}
		switch {
		case nd.Facts["workHeader"] == true:
			kinds["header"]++
			if gutterText(nd) != "       " {
				t.Errorf("group header %q gutter = %q, want blank", nd.Label, gutterText(nd))
			}
		case nd.Facts["workExtra"] == true:
			kinds["extra"]++
			if gutterText(nd) != "      │" {
				t.Errorf("Extras row %q gutter = %q, want the rail in the last column", nd.Label, gutterText(nd))
			}
		case nd.Facts["workGroup"] == true:
			kinds["alias"]++
		case nd.Facts["workItem"] == true:
			kinds["item"]++
		}
	})
	if kinds["header"] == 0 || kinds["extra"] < 2 || kinds["alias"] != 1 || kinds["item"] < 5 {
		t.Fatalf("the outline does not hold every kind of row: %v", kinds)
	}
	if got := drawnGutter(t, f.tm, "Raw item"); got != " ≈     " {
		t.Fatalf("raw item gutter = %q", got)
	}
	if got := drawnGutter(t, f.tm, "Laned item"); got != " ◆●    " {
		t.Fatalf("laned item gutter = %q, want refined and running", got)
	}

	// The parent has a real subtask: + while folded (as it opens), blank
	// while open.
	row := f.focus(t, f.parent.ID)
	if row.Node.Facts["hasSubtasks"] != true {
		t.Fatalf("parent facts = %v, want hasSubtasks", row.Node.Facts)
	}
	if got := drawnGutter(t, f.tm, "Parent item"); got != " ◆    +" {
		t.Fatalf("folded parent gutter = %q, want +", got)
	}
	f.d.Keys("z", "o")
	if got := drawnGutter(t, f.tm, "Parent item"); got != " ◆     " {
		t.Fatalf("open parent gutter = %q, want no +", got)
	}
	built := f.a.trees.syncBuilds
	for _, step := range []struct {
		keys []string
		want string
	}{{[]string{"z", "c"}, " ◆    +"}, {[]string{"z", "o"}, " ◆     "}, {[]string{"z", "a"}, " ◆    +"}, {[]string{"z", "a"}, " ◆     "}} {
		f.d.Keys(step.keys...)
		if got := drawnGutter(t, f.tm, "Parent item"); got != step.want {
			t.Fatalf("after %v the parent gutter = %q, want %q", step.keys, got, step.want)
		}
	}
	if f.a.trees.syncBuilds != built {
		t.Fatalf("folding rebuilt the outline %d times; the + must follow the fold live", f.a.trees.syncBuilds-built)
	}
	// A leaf never carries a +, and an item whose only children are Extras
	// rows shows none when it is folded.
	walkTreeNodes(f.tm.Nodes, func(nd tree.Node) {
		if (nd.ID == f.raw.ID || nd.ID == f.laned.ID) && (nd.Gutters[6].CollapsedGlyph != "" || nd.Facts["hasSubtasks"] != false) {
			t.Errorf("row %q has no subtask but its subtasks cell is %+v", nd.Label, nd.Gutters[6])
		}
	})
	f.focus(t, f.laned.ID)
	f.d.Keys("z", "c")
	if got := drawnGutter(t, f.tm, "Laned item"); strings.Contains(got, "+") {
		t.Fatalf("an item with only Extras rows shows + when folded: %q", got)
	}

	// The master opt-out restores the single-cell gutter.
	setSettingForTest(t, f.a, SetWorkMarkGutter, false)
	f.a.applySettings()
	f.resync()
	if f.tm.GutterCols != 0 {
		t.Fatalf("work.markGutter off: model still reserves %d columns", f.tm.GutterCols)
	}
	walkTreeNodes(f.tm.Nodes, func(nd tree.Node) {
		// Only the shared flag gutter (and a schema gutter rule's cell) stays.
		if len(nd.Gutters) > 4 {
			t.Errorf("work.markGutter off: row %q still has the Work gutter columns: %d cells", nd.Label, len(nd.Gutters))
		}
	})
}

// New tasks start raw whatever their length or page; the owner can opt back
// to refined, and nothing else is touched.
func TestWorkCaptureDefaultsToRaw(t *testing.T) {
	f := newWorkPageFixture(t)
	a, d := f.a, f.d
	byTitle := func(title string) data.Record {
		t.Helper()
		rec, err := a.Store.GetByField(data.KindTask, "title", title)
		if err != nil {
			t.Fatalf("%q: %v", title, err)
		}
		return *rec
	}
	f.focus(t, f.raw.ID)
	d.Keys("o")
	d.Type("Short line")
	d.Keys("enter", "esc")
	if got := byTitle("Short line"); got.Text(data.FieldReadiness) != data.ReadinessRaw {
		t.Fatalf("outline o stored readiness %q, want raw", got.Text(data.FieldReadiness))
	}

	// record.new: the form is pre-filled, so an untouched submit stores raw.
	newTask := func(title string, defaults map[string]any) data.Record {
		t.Helper()
		defaults["title"] = title
		d.Send(core.CommandEvent{Command: core.Command{ID: views.CmdNew, Args: map[string]any{"kind": data.KindTask, "submit": true, "defaults": defaults}, Actor: User}})
		return byTitle(title)
	}
	if got := newTask("Form task", map[string]any{"parent": f.proj.Ref()}); got.Text(data.FieldReadiness) != data.ReadinessRaw {
		t.Fatalf("record.new stored readiness %q, want raw", got.Text(data.FieldReadiness))
	}
	if got := newTask("Chosen readiness", map[string]any{"parent": f.proj.Ref(), data.FieldReadiness: data.ReadinessRefined}); got.Text(data.FieldReadiness) != data.ReadinessRefined {
		t.Fatalf("a readiness chosen in the form was replaced by %q", got.Text(data.FieldReadiness))
	}
	// Other human captures are stamped too; a chosen readiness is kept.
	fields := map[string]any{"title": "Pasted"}
	a.stampCaptureReadiness(data.KindTask, fields)
	chosen := map[string]any{data.FieldReadiness: data.ReadinessIdea}
	a.stampCaptureReadiness(data.KindTask, chosen)
	note := map[string]any{"title": "A note"}
	a.stampCaptureReadiness(data.KindNote, note)
	if fields[data.FieldReadiness] != data.ReadinessRaw || chosen[data.FieldReadiness] != data.ReadinessIdea || len(note) != 1 {
		t.Fatalf("stamp: task %v, chosen %v, note %v", fields, chosen, note)
	}

	// Existing tasks are left alone: empty still reads as refined.
	if got := f.task(t, f.parent); got.Text(data.FieldReadiness) != "" || data.Readiness(got) != data.ReadinessRefined {
		t.Fatalf("legacy task was touched: stored %q", got.Text(data.FieldReadiness))
	}
	// A clone is new work and never copies the source's refinement state.
	if !nonCloneableTreeFields[data.FieldReadiness] || !nonCloneableTreeFields[data.FieldIdeaPromotedAt] {
		t.Fatal("pasting a clone would copy readiness or ideaPromotedAt")
	}

	// The opt-out value.
	setSettingForTest(t, a, SetWorkDefaultCaptureReadiness, data.ReadinessRefined)
	a.applySettings()
	if got := newTask("Refined by default", map[string]any{"parent": f.proj.Ref()}); got.Text(data.FieldReadiness) != data.ReadinessRefined {
		t.Fatalf("work.defaultCaptureReadiness=refined stored %q", got.Text(data.FieldReadiness))
	}
	setSettingForTest(t, a, SetWorkDefaultCaptureReadiness, "nonsense")
	a.applySettings()
	if got := a.workDefaultCaptureReadiness(); got != data.ReadinessRaw {
		t.Fatalf("an unknown setting value reads as %q, want raw", got)
	}
}

// R refines the focused raw item. On one item that is not raw it says so and
// never widens to every raw item of the project.
func TestRefinerRunKeyOnRawAndNonRawItems(t *testing.T) {
	f := newWorkPageFixture(t)
	panes := func() int {
		t.Helper()
		res, err := f.a.Store.Query(data.Query{Kind: data.KindPane})
		if err != nil {
			t.Fatal(err)
		}
		return len(res.Items)
	}
	before := panes()
	f.focus(t, f.parent.ID)
	f.d.Keys("R")
	if status := f.a.Status(); !strings.Contains(status, "this task is refined") || !strings.Contains(status, "g u") || f.a.Modal() != "" || panes() != before {
		t.Fatalf("R on a refined item: status %q modal %q panes %d (was %d)", status, f.a.Modal(), panes(), before)
	}
	f.focus(t, f.raw.ID)
	f.d.Keys("R")
	if f.a.Modal() != refinerPromptScope {
		t.Fatalf("R on a raw item did not open the refiner prompt: modal %q status %q", f.a.Modal(), f.a.Status())
	}
	if frame := f.d.Frame(); !strings.Contains(frame, f.raw.ID) {
		t.Fatalf("the refiner prompt does not name the raw item:\n%s", frame)
	}
	f.d.Keys("q")

	// g u makes the refined item raw, as the hint says; then R takes it.
	f.focus(t, f.parent.ID)
	f.d.Keys("g", "u")
	if got := f.task(t, f.parent); data.Readiness(got) != data.ReadinessRaw {
		t.Fatalf("g u left readiness %q, want raw", data.Readiness(got))
	}
	f.focus(t, f.parent.ID)
	f.d.Keys("R")
	if f.a.Modal() != refinerPromptScope {
		t.Fatalf("R after g u: modal %q status %q", f.a.Modal(), f.a.Status())
	}
}

// A proposal that is also queued keeps its settle keys: the guard reads the
// readiness fact, not the summary mark.
func TestRefinerProposalKeysSurviveAnotherMark(t *testing.T) {
	f := newWorkPageFixture(t)
	f.patch(t, f.raw, map[string]any{data.FieldReadiness: data.ReadinessProposed, data.FieldQueueName: "review"})
	row := f.focus(t, f.raw.ID)
	if row.Node.Facts["workMark"] != "queued" || row.Node.Facts["readiness"] != data.ReadinessProposed || row.Node.Facts["refinementMark"] != "proposal" || row.Node.Facts["pipelineMark"] != "queued" {
		t.Fatalf("queued proposal facts = %v", row.Node.Facts)
	}
	f.d.Keys("alt+d")
	if got := f.task(t, f.raw); !got.IsArchived() {
		t.Fatalf("alt+d on a queued proposal did not deny it (status %q)", f.a.Status())
	}
}

// All five views are one key away, from the content and from the nav, and
// Lanes keeps its nav row.
func TestWorkViewsReachableByKey(t *testing.T) {
	f := newWorkPageFixture(t)
	a, d := f.a, f.d
	view := func() string { return a.workView(f.proj.ID) }
	for i, want := range []string{WorkViewOutline, WorkViewQueue, WorkViewActive, WorkViewLanes, WorkViewThreads} {
		d.Keys("alt+" + string(rune('1'+i)))
		if view() != want {
			t.Fatalf("alt+%d: view %q, want %q (status %q)", i+1, view(), want, a.Status())
		}
	}
	for _, want := range []string{WorkViewLanes, WorkViewActive} {
		d.Keys("alt+V")
		if view() != want {
			t.Fatalf("alt+V: view %q, want %q", view(), want)
		}
	}
	if frame := d.Frame(); !strings.Contains(frame, "Lanes") || !strings.Contains(frame, "Threads") || !strings.Contains(frame, "[Active]") {
		t.Fatalf("the tab strip does not list every view:\n%s", frame)
	}

	// From the nav's Work row.
	a.Shell.State = withFocus(a.State(), projectNavPrefix+projectWorkSection)
	a.viewMemo.gen++
	_ = d.Frame()
	if a.Focus() != projectNavPrefix+projectWorkSection {
		t.Fatalf("could not focus the Work nav row: focus %q", a.Focus())
	}
	d.Keys("alt+4")
	if view() != WorkViewLanes {
		t.Fatalf("alt+4 from the nav: view %q (focus %q, status %q)", view(), a.Focus(), a.Status())
	}

	// Lanes keeps its own nav row beside Work; the rest stay merged.
	keys := "," + navDefKeys(a.projectNavSectionDefs()) + ","
	for _, gone := range []string{",tasks,", ",queues,", ",threads,"} {
		if strings.Contains(keys, gone) {
			t.Fatalf("unified nav still lists %s: %s", gone, keys)
		}
	}
	if !strings.Contains(keys, ",work,") || !strings.Contains(keys, ",lanes,") {
		t.Fatalf("unified nav = %s, want Work and Lanes", keys)
	}
	ws := a.collectProjectWorkspaceData("Gutter Project", refPtr(f.proj.Ref()))
	if rows, _ := a.buildProjectNavChildren(ws, "lanes", "", true, false); len(rows) != 1 {
		t.Fatalf("the Lanes nav row lists %d lanes, want the project's one", len(rows))
	}

	// Both opt-outs.
	setSettingForTest(t, a, SetWorkNavLanes, false)
	setSettingForTest(t, a, SetWorkShowExtraViews, false)
	a.applySettings()
	if keys := navDefKeys(a.projectNavSectionDefs()); strings.Contains(","+keys+",", ",lanes,") {
		t.Fatalf("work.navLanes off: nav = %s", keys)
	}
	d.Keys("alt+1")
	for _, want := range []string{WorkViewQueue, WorkViewActive, WorkViewOutline} {
		d.Send(core.CommandEvent{Command: core.Command{ID: CmdWorkViewCycle, Actor: User}})
		if view() != want {
			t.Fatalf("work.showExtraViews off: cycle reached %q, want %q", view(), want)
		}
	}
	d.Keys("alt+5")
	if view() != WorkViewThreads {
		t.Fatalf("work.showExtraViews off: alt+5 reached %q, want threads", view())
	}
}

func refPtr(ref core.Ref) *core.Ref { return &ref }

// x on the embedded Queue view with nothing selected does nothing; it never
// falls through to closing the Project tab.
func TestWorkQueueViewXKeepsProjectTab(t *testing.T) {
	f := newWorkPageFixture(t)
	f.d.Keys("alt+2")
	if f.a.workView(f.proj.ID) != WorkViewQueue {
		t.Fatalf("view %q, want queue", f.a.workView(f.proj.ID))
	}
	if facts := f.a.workFocusFacts(f.a.State()); facts["workSection"] != true || facts["queuePageActive"] != true {
		t.Fatalf("focus facts on the Queue view = %v", facts)
	}
	page := f.a.State().ActivePage
	f.d.Keys("x")
	if !slices.Contains(f.a.projectCtrl().openTabs, f.proj.ID) || f.a.State().ActivePage != page {
		t.Fatalf("x on the empty Queue view closed the Project tab (page %q, was %q)", f.a.State().ActivePage, page)
	}
	// On the outline too: x is not a Work key, and the tab stays.
	f.d.Keys("alt+1", "x")
	if !slices.Contains(f.a.projectCtrl().openTabs, f.proj.ID) {
		t.Fatal("x on the Work outline closed the Project tab")
	}
	// From the nav the key is the tab's again: the Panes keys and x read the
	// same fact, so they are only held back while focus is inside Work.
	f.a.Shell.State = withFocus(f.a.State(), projectNavPrefix+projectWorkSection)
	if facts := f.a.workFocusFacts(f.a.State()); facts["workSection"] != false {
		t.Fatalf("focus facts on the nav = %v", facts)
	}
	f.a.viewMemo.gen++
	_ = f.d.Frame()
	f.d.Keys("x")
	if slices.Contains(f.a.projectCtrl().openTabs, f.proj.ID) {
		t.Fatal("x on the nav no longer closes the Project tab")
	}
}

// An "also here" row is its item: keys act on the real task. A group header
// and an Extras row are no item: record keys do nothing there, and a batch
// that spans them skips them.
func TestWorkVirtualRowsTargetRealItems(t *testing.T) {
	f := newWorkPageFixture(t)
	alias := f.aliasID(t)
	header := "workgroup:feature:" + f.featureA.ID

	row := f.focus(t, alias)
	if id, _, ok := taskOfTreeRow(row); !ok || id != f.shared.ID {
		t.Fatalf("alias row resolves to %q (%v), want the shared item", id, ok)
	}
	f.d.Keys("m")
	if !f.task(t, f.shared).IsStarred() {
		t.Fatalf("m on the alias row did not star the real item (status %q)", f.a.Status())
	}
	f.focus(t, alias)
	f.d.Keys("g", "u")
	if got := f.task(t, f.shared); data.Readiness(got) != data.ReadinessRaw {
		t.Fatalf("g u on the alias row left readiness %q", data.Readiness(got))
	}

	row = f.focus(t, header)
	if _, _, ok := taskOfTreeRow(row); ok {
		t.Fatal("a group header resolved to a task")
	}
	changes := f.a.storeRev()
	for _, key := range [][]string{{"m"}, {"e"}, {"w"}, {"g", "u"}, {"g", "x"}, {"Z"}, {"J"}, {">"}} {
		f.focus(t, header)
		f.d.Keys(key...)
		if f.a.Modal() != "" {
			t.Fatalf("%v on a group header opened %q", key, f.a.Modal())
		}
	}
	if f.a.storeRev() != changes {
		t.Fatalf("keys on a group header changed the store (status %q)", f.a.Status())
	}

	// Batch: the Extras rows and the header drop out, the alias and its item
	// count once.
	f.focus(t, f.laned.ID)
	f.d.Keys("t")
	_ = f.d.Frame()
	var ids []string
	walkTreeNodes(f.tm.Nodes, func(nd tree.Node) {
		if nd.Facts["workExtra"] == true || nd.Facts["workHeader"] == true || nd.ID == alias || nd.ID == f.shared.ID || nd.ID == f.laned.ID {
			ids = append(ids, nd.ID)
		}
	})
	refs := treeRefsForIDs(f.tm.Nodes, data.KindTask, ids)
	want := []core.Ref{f.shared.Ref(), f.laned.Ref()}
	slices.SortFunc(refs, func(x, y core.Ref) int { return strings.Compare(x.ID, y.ID) })
	slices.SortFunc(want, func(x, y core.Ref) int { return strings.Compare(x.ID, y.ID) })
	if !slices.Equal(refs, want) {
		t.Fatalf("batch over %d rows = %v, want only the two real items %v", len(ids), refs, want)
	}
	// m on a lane's Extras row leaves the lane alone.
	laneRow := ""
	walkTreeNodes(f.tm.Nodes, func(nd tree.Node) {
		if nd.Facts["workExtraKind"] == views.WorkExtraKindLane {
			laneRow = nd.ID
		}
	})
	f.focus(t, laneRow)
	f.d.Keys("m")
	if lane, _ := f.a.Store.Get(f.lane.Ref()); lane.IsStarred() {
		t.Fatal("m on an Extras lane row starred the lane")
	}
}

// g x marks finished work reviewed, and g ? opens the legend.
func TestWorkReviewAndLegendKeys(t *testing.T) {
	f := newWorkPageFixture(t)
	f.patch(t, f.parent, map[string]any{"workStatus": "done"})
	f.focus(t, f.parent.ID)
	f.d.Keys("g", "x")
	if got := f.task(t, f.parent); !data.IsOwnerReviewed(got) {
		t.Fatalf("g x did not mark the item reviewed (status %q)", f.a.Status())
	}
	f.d.Keys("g", "?")
	if f.a.activePicker(CmdWorkLegend) == nil {
		t.Fatalf("g ? did not open the legend (modal %q)", f.a.Modal())
	}
	f.d.Keys("q")
	f.focus(t, f.raw.ID)
	f.d.Keys("alt+i")
	if got := f.task(t, f.raw); data.Readiness(got) != data.ReadinessIdea {
		t.Fatalf("alt+i left readiness %q, want idea", data.Readiness(got))
	}
	f.focus(t, f.raw.ID)
	f.d.Keys("alt+p")
	if got := f.task(t, f.raw); got.Text(data.FieldIdeaPromotedAt) == "" || !strings.Contains(f.a.Status(), "Promoted idea") {
		t.Fatalf("alt+p did not promote the idea: %v (status %q)", got.Fields, f.a.Status())
	}
}
