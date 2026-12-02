package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

type projectWorkspaceFixture struct {
	app       *App
	driver    *Driver
	proj      data.Record
	subTask   data.Record
	mainPane  data.Record
	sidePane  data.Record
	rootLane  data.Record
	childLane data.Record
	projPage  data.Record
	official  data.Record
	doc       data.Record
	aboutNote data.Record
	openQ     data.Record
	answeredQ data.Record
	cmdRec    data.Record
}

func setupProjectWorkspaceFixture(t *testing.T) *projectWorkspaceFixture {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	mk := func(kind string, fields map[string]any) data.Record {
		t.Helper()
		rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
		if err != nil {
			t.Fatalf("create %s: %v", kind, err)
		}
		return *rec
	}

	now := time.Now().UTC()
	f := &projectWorkspaceFixture{}
	f.proj = mk(data.KindTask, map[string]any{
		"title":       "Apollo",
		"description": "Project workspace test fixture",
		"repo":        "ofam/apollo",
		"defaultDir":  "/tmp/apollo-main",
		"workStatus":  "active",
	})
	f.subTask = mk(data.KindTask, map[string]any{
		"title":      "Build nav shell",
		"parent":     f.proj.Ref(),
		"workStatus": "todo",
	})
	f.mainPane = mk(data.KindPane, map[string]any{
		"title":      "claude: apollo",
		"task":       f.subTask.Ref(),
		"cwd":        "/tmp/apollo-main",
		"runStatus":  "running",
		"promptedAt": now.Format(data.TimeFormat),
	})
	f.sidePane = mk(data.KindPane, map[string]any{
		"title":      "shell: tests",
		"parentPane": f.mainPane.Ref(),
		"role":       data.RoleSideTerm,
		"cwd":        "/tmp/apollo-main",
		"runStatus":  "idle",
		"promptedAt": now.Add(-time.Minute).Format(data.TimeFormat),
	})
	f.rootLane = mk(data.KindLane, map[string]any{
		"title":      "Workspace Wave",
		"task":       f.proj.Ref(),
		"laneStatus": "running",
		"branch":     "feat/workspace",
		"worktree":   "/tmp/apollo-wt",
		"repo":       "ofam/apollo",
	})
	f.childLane = mk(data.KindLane, map[string]any{
		"title":      "Nav Shell Slice",
		"task":       f.proj.Ref(),
		"parentLane": f.rootLane.Ref(),
		"laneStatus": "planned",
	})
	// Project-only page (empty pane!) linked only via task.
	f.projPage = mk(data.KindPage, map[string]any{
		"title":    "Architecture Spec",
		"slug":     "arch-spec",
		"pageKind": "plan",
		"pinned":   true,
		"task":     f.proj.Ref(),
		"root": ui.ViewNode{
			Kind: ui.KindMarkdown,
			ID:   "arch.md",
			Props: map[string]any{
				"markdown": "# Apollo Architecture\n\nProject-scoped page without a pane.",
			},
		},
	})
	var errAdd error
	f.official, _, errAdd = store.AddOfficialProjectContext(data.OfficialContextInput{
		ProjectID: f.proj.ID,
		Title:     "Apollo PRD",
		Value:     "https://docs.google.com/document/d/apollo-prd/edit",
		Notes:     "Canonical product requirements",
		Pinned:    true,
	}, User)
	if errAdd != nil {
		t.Fatal(errAdd)
	}
	f.doc = mk(data.KindDocument, map[string]any{
		"title": "Runbook",
		"body":  "# Runbook\n\nDeploy checklist.",
		"task":  f.proj.Ref(),
	})
	f.aboutNote = mk(data.KindNote, map[string]any{
		"title":      "Agent observation",
		"body":       "Noticed clean separation of concerns.",
		"authorKind": "agent",
	})
	if _, _, err := store.Relate(data.RelateInput{From: f.aboutNote.Ref(), Kind: data.RelAbout, To: f.subTask.Ref()}, User); err != nil {
		t.Fatal(err)
	}
	f.answeredQ = mk(data.KindQuestion, map[string]any{
		"prompt":       "Use SQLite?",
		"questionKind": "decision",
		"status":       "answered",
		"answer":       "Yes",
		"task":         f.proj.Ref(),
	})
	f.openQ = mk(data.KindQuestion, map[string]any{
		"prompt":       "Ship phase 1 today?",
		"questionKind": "decision",
		"status":       "open",
		"task":         f.proj.Ref(),
	})
	f.cmdRec = mk(data.KindCommand, map[string]any{
		"title":   "Run unit tests",
		"command": "go test ./...",
		"task":    f.proj.Ref(),
	})

	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	separateWorkNavForTest(a)
	t.Cleanup(func() { a.Close() })
	for _, item := range []struct{ kind, value string }{
		{"url", "https://example.com/scraped"},
		{"pr", "https://github.com/ofam/apollo/pull/42"},
	} {
		mk(data.KindContext, map[string]any{
			"title": item.value, "value": item.value, "contextKind": item.kind, "source": "response",
			"pane": f.mainPane.Ref(), "task": f.subTask.Ref(), "readAt": data.WriteTime{},
		})
	}

	f.app = a
	f.driver = NewDriver(a, 165, 40)
	return f
}

func selectProjectSection(t *testing.T, f *projectWorkspaceFixture, key string) {
	t.Helper()
	f.driver.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectSectionSelect, Args: map[string]any{"section": key}, Actor: User}})
	if got := f.app.projectCtrl().activeSection(f.proj.ID); got != key {
		t.Fatalf("activeSection = %q, want %q", got, key)
	}
}

func TestProjectWorkspaceSectionsAndOfficialContext(t *testing.T) {
	f := setupProjectWorkspaceFixture(t)
	a, d := f.app, f.driver
	a.cfg.userSettings[SetProjectPortalOnP] = false
	a.cfg.userSettings[SetProjectsHomeStarredGrid] = false
	a.reloadSettings()
	a.applySettings()

	// Open Project Page via P from the main pane row.
	d.Keys("P")
	if a.Space() != SpacePanes || a.Focus() != projectNavPrefix+"home" {
		t.Fatalf("P did not open Project workspace nav: space=%q focus=%q", a.Space(), a.Focus())
	}

	// Home section shows project summary, official context preview, active lanes, and open questions.
	homeFrame := d.Frame()
	for _, want := range []string{
		"Project · Apollo",
		"CORE", "CONTEXT", "WORKSPACE", "KNOWLEDGE",
		"Home", "Tasks", "Pages", "Needs Attention",
		"Apollo PRD", "Workspace Wave", "Ship phase 1 today?",
	} {
		if !strings.Contains(homeFrame, want) {
			t.Fatalf("home frame missing %q:\n%s", want, homeFrame)
		}
	}

	// Context section: Official items appear first, followed by scraped/collected items.
	selectProjectSection(t, f, "context")
	ctxFrame := d.Frame()
	for _, want := range []string{"★ Official (Auto)", "Apollo PRD", "[official · auto]", "https://example.com/scraped"} {
		if !strings.Contains(ctxFrame, want) {
			t.Fatalf("context frame missing %q:\n%s", want, ctxFrame)
		}
	}
	ctxTbl := a.nav.tables[projectContextTable]
	if ctxTbl == nil || len(ctxTbl.Rows) < 3 {
		t.Fatalf("expected >= 3 context rows, got %+v", ctxTbl)
	}
	if ctxTbl.Rows[0].Facts["official"] != true {
		t.Fatalf("expected official row first, got row[0] facts=%+v", ctxTbl.Rows[0].Facts)
	}

	// Move to a non-official scraped item and toggle official with p.
	targetIdx := -1
	for i, r := range ctxTbl.Rows {
		if r.Facts["official"] != true {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		t.Fatal("expected at least one non-official context row")
	}
	ctxTbl.SelectedIdx = targetIdx
	ctxTbl.Focused()
	d.Keys("p")
	officials, err := a.Store.OfficialProjectContext(f.proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(officials) != 2 {
		t.Fatalf("after p promote, official count = %d, want 2 (status=%q)", len(officials), a.Status())
	}
	// Toggle official back off on the same item.
	d.Keys("p")
	officials, err = a.Store.OfficialProjectContext(f.proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(officials) != 1 {
		t.Fatalf("after second p demote, official count = %d, want 1", len(officials))
	}

	// Add an Official Context item via N modal (Google Sheet auto-classified as "sheet").
	d.Keys("N")
	if a.Modal() != projectContextOfficialModalID {
		t.Fatalf("N did not open official context modal: modal=%q", a.Modal())
	}
	fm := a.activeForm(projectContextOfficialModalID)
	if fm == nil {
		t.Fatal("expected active official context form modal")
	}
	fm.SetValue("value", "https://docs.google.com/spreadsheets/d/apollo-kpi/edit")
	fm.SetValue("title", "Apollo KPIs")
	fm.SetValue("notes", "Weekly metrics tracker")
	d.Keys("ctrl+s")
	if a.Modal() != "" {
		t.Fatalf("ctrl+s did not close modal: modal=%q status=%q", a.Modal(), a.Status())
	}
	officials, err = a.Store.OfficialProjectContext(f.proj.ID)
	if err != nil || len(officials) != 2 {
		t.Fatalf("expected 2 official items after modal submit, got %d err=%v", len(officials), err)
	}
	foundSheet := false
	for _, rec := range officials {
		if rec.Text("title") == "Apollo KPIs" && rec.Text("contextKind") == "sheet" && rec.Bool("official") {
			foundSheet = true
		}
	}
	if !foundSheet {
		t.Fatalf("expected auto-classified sheet official context, got %+v", officials)
	}

	// Pinned section shows curated official items.
	selectProjectSection(t, f, "pinned")
	if pinnedFrame := d.Frame(); !strings.Contains(pinnedFrame, "Apollo PRD") || !strings.Contains(pinnedFrame, "Apollo KPIs") {
		t.Fatalf("pinned section missing official items:\n%s", pinnedFrame)
	}

	// Pages section: includes pinned Tasks (Outline) entry + project-only ui.page (no pane).
	selectProjectSection(t, f, "pages")
	pagesFrame := d.Frame()
	if !strings.Contains(pagesFrame, "Tasks (Outline)") || !strings.Contains(pagesFrame, "Architecture Spec") {
		t.Fatalf("pages section missing outline entry or project-only page:\n%s", pagesFrame)
	}
	// Move down to Architecture Spec row and open inline with enter.
	d.Keys("j", "enter")
	if a.projectCtrl().openPageID(f.proj.ID) != f.projPage.ID {
		t.Fatalf("enter did not open inline ui.page: openPageID=%q want=%q", a.projectCtrl().openPageID(f.proj.ID), f.projPage.ID)
	}
	if openFrame := d.Frame(); !strings.Contains(openFrame, "Apollo Architecture") {
		t.Fatalf("open inline page missing markdown content:\n%s", openFrame)
	}
	// Press esc to return to Pages index cleanly.
	d.Keys("esc")
	if a.projectCtrl().openPageID(f.proj.ID) != "" || a.Focus() != projectPagesTable {
		t.Fatalf("esc did not return to pages index: openPage=%q focus=%q", a.projectCtrl().openPageID(f.proj.ID), a.Focus())
	}

	// Signals placeholder: navigate into it and press esc back to nav.
	selectProjectSection(t, f, "signals")
	if a.Focus() != projectSignalsNodeID {
		t.Fatalf("signals section focus = %q, want %q", a.Focus(), projectSignalsNodeID)
	}
	if sigFrame := d.Frame(); !strings.Contains(sigFrame, "0 items needing attention") || !strings.Contains(sigFrame, "Phase 2") {
		t.Fatalf("signals placeholder frame missing expected copy:\n%s", sigFrame)
	}
	d.Keys("esc")
	if a.Focus() != projectNavPrefix+"signals" {
		t.Fatalf("esc from signals did not return to project.nav.signals: focus=%q", a.Focus())
	}

	// Panes section: nested side pane appears under parent pane.
	selectProjectSection(t, f, "panes")
	panesTM := a.projectCtrl().trees[projectPanesTree]
	if panesTM == nil || len(panesTM.Nodes) != 1 || len(panesTM.Nodes[0].Children) != 1 {
		t.Fatalf("expected 1 root pane with 1 nested side pane child, got %+v", panesTM)
	}
	if panesTM.Nodes[0].Children[0].ID != f.sidePane.ID {
		t.Fatalf("expected nested side pane %q, got %q", f.sidePane.ID, panesTM.Nodes[0].Children[0].ID)
	}

	// Lanes section: child lane nested under root lane.
	selectProjectSection(t, f, "lanes")
	lanesTM := a.projectCtrl().trees[projectLanesTree]
	if lanesTM == nil || len(lanesTM.Nodes) != 1 || len(lanesTM.Nodes[0].Children) != 1 {
		t.Fatalf("expected 1 root lane with 1 child lane, got %+v", lanesTM)
	}

	// Worktrees section: shows lane worktree + project defaultDir.
	selectProjectSection(t, f, "worktrees")
	if wtFrame := d.Frame(); !strings.Contains(wtFrame, "/tmp/apollo-wt") || !strings.Contains(wtFrame, "feat/workspace") || !strings.Contains(wtFrame, "/tmp/apollo-main") {
		t.Fatalf("worktrees section missing expected entries:\n%s", wtFrame)
	}

	// PRs section: the harvested PR URL made a pr record (context link
	// rule); project.prRecords lists it, off lists the context item.
	selectProjectSection(t, f, "prs")
	if prFrame := d.Frame(); !strings.Contains(prFrame, "ofam/apollo") {
		t.Fatalf("prs section missing harvested PR:\n%s", prFrame)
	}
	if tbl := a.projectCtrl().tables[projectPRsTable]; tbl == nil || len(tbl.Rows) != 1 || tbl.Rows[0].Ref == nil || tbl.Rows[0].Ref.Kind != data.KindPR {
		t.Fatalf("prs section rows = %+v, want one pr record", tbl)
	}
	setSettingForTest(t, a, SetProjectPRRecords, false)
	a.applySettings()
	selectProjectSection(t, f, "documents")
	selectProjectSection(t, f, "prs")
	if prFrame := d.Frame(); !strings.Contains(prFrame, "ofam/apollo") {
		t.Fatalf("prs section (context items) missing harvested PR:\n%s", prFrame)
	}
	if tbl := a.projectCtrl().tables[projectPRsTable]; tbl == nil || len(tbl.Rows) != 1 || tbl.Rows[0].Ref == nil || tbl.Rows[0].Ref.Kind != data.KindContext {
		t.Fatalf("prs section rows with project.prRecords off = %+v, want the context item", tbl)
	}
	setSettingForTest(t, a, SetProjectPRRecords, true)

	// Documents section: shows project document.
	selectProjectSection(t, f, "documents")
	if docFrame := d.Frame(); !strings.Contains(docFrame, "Runbook") {
		t.Fatalf("documents section missing Runbook:\n%s", docFrame)
	}

	// Notes section: shows RelAbout note with target task and authorKind.
	selectProjectSection(t, f, "notes")
	if noteFrame := d.Frame(); !strings.Contains(noteFrame, "Agent observation") || !strings.Contains(noteFrame, "Build nav shell") || !strings.Contains(noteFrame, "agent") {
		t.Fatalf("notes section missing expected note details:\n%s", noteFrame)
	}

	// Questions section: open question sorted before answered question.
	selectProjectSection(t, f, "questions")
	qTbl := a.nav.tables[projectQuestionsTable]
	if qTbl == nil || len(qTbl.Rows) != 2 || qTbl.Rows[0].Ref.ID != f.openQ.ID {
		t.Fatalf("expected open question first in questions table, got %+v", qTbl)
	}

	// Commands section: shows command recipe.
	selectProjectSection(t, f, "commands")
	if cmdFrame := d.Frame(); !strings.Contains(cmdFrame, "Run unit tests") || !strings.Contains(cmdFrame, "go test") {
		t.Fatalf("commands section missing recipe:\n%s", cmdFrame)
	}
}

func TestProjectWorkspaceSettingsOverridesAndOptOut(t *testing.T) {
	f := setupProjectWorkspaceFixture(t)
	a, d := f.app, f.driver

	// 1. project.navSections override restricts and orders left nav sections in 1 Panes.
	a.cfg.userSettings[SetProjectPortalOnP] = false
	a.cfg.userSettings[SetProjectNavSections] = "context,home,worktrees"
	a.reloadSettings()
	a.applySettings()

	d.Keys("P")
	root := a.View(a.State())
	if root.Find(projectNavPrefix+"context") == nil || root.Find(projectNavPrefix+"home") == nil || root.Find(projectNavPrefix+"worktrees") == nil {
		t.Fatal("expected overridden nav sections to be present")
	}
	if root.Find(projectNavPrefix+"signals") != nil || root.Find(projectNavPrefix+"commands") != nil {
		t.Fatal("excluded nav sections should not appear when project.navSections is set")
	}

	// 2. project.outlineAsPage = false falls back to flat task table in Tasks section.
	a.cfg.userSettings[SetProjectNavSections] = ""
	a.cfg.userSettings[SetProjectOutlineAsPage] = false
	a.reloadSettings()
	a.applySettings()
	selectProjectSection(t, f, "tasks")
	if a.Focus() != projectTasksFlatTable {
		t.Fatalf("outlineAsPage=false focus = %q, want %q", a.Focus(), projectTasksFlatTable)
	}

	snap, err := a.Store.LoadShowSnapshot(f.proj.Ref())
	if err != nil {
		t.Fatal(err)
	}
	related := views.ShowView(snap, "")
	if related.Find("show.sec.rel.about.in."+data.RefText(f.aboutNote.Ref())) == nil {
		t.Fatal("project Show relations did not include the descendant's note")
	}

	// 3. project.workspaceInPanes = false opts out of workspace shell and restores P -> Show page.
	a.cfg.userSettings[SetProjectWorkspaceInPanes] = false
	a.reloadSettings()
	a.applySettings()
	root = a.View(a.State())
	if root.Find("project.nav") != nil {
		t.Fatal("expected project.nav to be hidden when project.workspaceInPanes=false")
	}
	if root.Find(projectContextTable) == nil {
		t.Fatal("expected fallback projectContextTable when project.workspaceInPanes=false")
	}
	a.Shell.State = withFocus(a.State(), projectContextTable)
	d.Keys("P")
	if shown, ok := a.Showing(); !ok || shown != f.proj.Ref() || !isViewTabID(a.Space()) {
		t.Fatalf("P with workspaceInPanes=false: space=%q showing=%v ok=%v, want %v", a.Space(), shown, ok, f.proj.Ref())
	}
	_ = views.ScopeProjectNav
}

func TestProjectLaneMembershipInNavAndSection(t *testing.T) {
	f := setupProjectWorkspaceFixture(t)
	a, d := f.app, f.driver
	addLane := func(title, relation string, target core.Ref) *data.Record {
		t.Helper()
		lane, _, err := a.Store.Create(data.CreateInput{Kind: data.KindLane, Fields: map[string]any{"title": title}}, User)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := a.Store.Relate(data.RelateInput{From: lane.Ref(), Kind: relation, To: target}, User); err != nil {
			t.Fatal(err)
		}
		return lane
	}
	tracked := addLane("Tracked to child task", "track", f.subTask.Ref())
	claimed := addLane("Claimed by side pane", data.RelClaim, f.sidePane.Ref())

	d.Keys("P")
	a.Shell.State = withFocus(a.State(), projectNavPrefix+"lanes")
	d.Keys("space")
	root := a.View(a.State())
	for _, lane := range []*data.Record{tracked, claimed} {
		if root.Find(projectNavNodePrefix+"lanes."+lane.ID) == nil {
			t.Errorf("%s did not appear in Project Nav", lane.Text("title"))
		}
	}
	selectProjectSection(t, f, "lanes")
	treeModel := a.projectCtrl().trees[projectLanesTree]
	if treeModel == nil {
		t.Fatal("Lanes section did not build a tree")
	}
	for _, lane := range []*data.Record{tracked, claimed} {
		if !strings.Contains(d.Frame(), lane.Text("title")) {
			t.Errorf("%s did not appear in Project Lanes", lane.Text("title"))
		}
	}
}

func TestProjectPortalNavPriorityOrderAndOptOut(t *testing.T) {
	f := setupProjectWorkspaceFixture(t)
	a, d := f.app, f.driver

	d.Keys("P")
	if !isProjectTab(a.Space()) {
		t.Fatalf("expected project portal tab, got %q", a.Space())
	}

	navSectionKeys := func() []string {
		root := a.View(a.State())
		list := root.Find("project.nav.list")
		if list == nil {
			t.Fatal("missing project.nav.list")
		}
		var keys []string
		for _, ch := range list.Children {
			if ch.Facts != nil && ch.Facts["isNavSection"] == true {
				if sec, ok := ch.Facts["section"].(string); ok {
					keys = append(keys, sec)
				}
			}
		}
		return keys
	}

	// Default (ui.projectNavPriorityOrder=true): Home -> Panes -> Tasks -> Lanes -> Pages -> Documents first.
	got := navSectionKeys()
	wantTop := []string{"home", "panes", "tasks", "lanes", "pages", "documents"}
	if len(got) < len(wantTop) || strings.Join(got[:len(wantTop)], ",") != strings.Join(wantTop, ",") {
		t.Fatalf("priority nav top 6 = %v, want prefix %v", got, wantTop)
	}
	// Everything else appears cleanly below Documents.
	rest := strings.Join(got[len(wantTop):], ",")
	for _, other := range []string{"context", "pinned", projectQueueSection, projectThreadsSection, "worktrees", "prs", "signals", "notes", "questions", "commands"} {
		if !strings.Contains(","+rest+",", ","+other+",") {
			t.Fatalf("expected section %q below top 6, got tail %v", other, got[len(wantTop):])
		}
	}

	// Opt-out (ui.projectNavPriorityOrder=false) restores legacy section order.
	a.cfg.userSettings[SetProjectNavPriorityOrder] = false
	a.reloadSettings()
	a.applySettings()

	gotLegacy := navSectionKeys()
	wantLegacyPrefix := []string{"home", "tasks", "pages", "signals", "context", "pinned", "panes", "lanes"}
	if len(gotLegacy) < len(wantLegacyPrefix) || strings.Join(gotLegacy[:len(wantLegacyPrefix)], ",") != strings.Join(wantLegacyPrefix, ",") {
		t.Fatalf("legacy nav order = %v, want prefix %v", gotLegacy, wantLegacyPrefix)
	}
}

func TestProjectPortalNewestFirstSorting(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	mk := func(kind string, fields map[string]any) data.Record {
		t.Helper()
		rec, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
		if err != nil {
			t.Fatalf("create %s: %v", kind, err)
		}
		time.Sleep(2 * time.Millisecond)
		return *rec
	}

	proj := mk(data.KindTask, map[string]any{"title": "Chrono", "workStatus": "active"})

	// Pages: older pinned+unread page, middle page, newest read unpinned page -> strictly newest at top!
	oldPinnedPage := mk(data.KindPage, map[string]any{
		"title": "Old Pinned Page", "slug": "old-pinned", "pageKind": "plan", "pinned": true, "task": proj.Ref(),
	})
	midPage := mk(data.KindPage, map[string]any{
		"title": "Mid Page", "slug": "mid-page", "pageKind": "report", "task": proj.Ref(),
	})
	newestPage := mk(data.KindPage, map[string]any{
		"title": "Newest Page", "slug": "newest-page", "pageKind": "report", "task": proj.Ref(), "viewedAt": data.WriteTime{},
	})

	// Documents: oldest -> middle -> newest (then touch oldest so UpdatedAt bumps it to top!).
	docOld := mk(data.KindDocument, map[string]any{"title": "Doc 1", "body": "v1", "task": proj.Ref()})
	docMid := mk(data.KindDocument, map[string]any{"title": "Doc 2", "body": "v2", "task": proj.Ref()})
	docNew := mk(data.KindDocument, map[string]any{"title": "Doc 3", "body": "v3", "task": proj.Ref()})

	// Notes & Commands: created oldest -> newest.
	noteOld := mk(data.KindNote, map[string]any{"title": "Note Old", "body": "old", "task": proj.Ref()})
	noteNew := mk(data.KindNote, map[string]any{"title": "Note New", "body": "new", "task": proj.Ref()})
	cmdOld := mk(data.KindCommand, map[string]any{"title": "Cmd Old", "command": "echo 1", "task": proj.Ref()})
	cmdNew := mk(data.KindCommand, map[string]any{"title": "Cmd New", "command": "echo 2", "task": proj.Ref()})

	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	d := NewDriver(a, 160, 40)

	a.ensureProjectTabOpen(proj.ID)
	d.Keys("4")

	navChildIDs := func(secKey string) []string {
		a.projectCtrl().setNavSectionExpanded(proj.ID, secKey, true)
		a.viewMemo.gen++
		root := a.View(a.State())
		list := root.Find("project.nav.list")
		if list == nil {
			t.Fatal("missing project.nav.list")
		}
		var ids []string
		for _, ch := range list.Children {
			if ch.Facts != nil && ch.Facts["navNode"] == true && ch.Facts["section"] == secKey {
				if id, ok := ch.Facts["navNodeId"].(string); ok {
					ids = append(ids, id)
				}
			}
		}
		return ids
	}

	// 1. Pages left-nav AND project.pages.table strictly newest-at-top (newestPage -> midPage -> oldPinnedPage).
	wantPages := []string{newestPage.ID, midPage.ID, oldPinnedPage.ID}
	if got := navChildIDs("pages"); strings.Join(got, ",") != strings.Join(wantPages, ",") {
		t.Fatalf("pages nav children = %v, want newest-first %v", got, wantPages)
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectSectionSelect, Args: map[string]any{"section": "pages"}, Actor: User}})
	_ = d.Frame()
	pTbl := a.nav.tables[projectPagesTable]
	if pTbl == nil || len(pTbl.Rows) != 4 {
		t.Fatalf("expected 4 rows in pages table (outline + 3 pages), got %+v", pTbl)
	}
	gotPageTable := []string{pTbl.Rows[1].Ref.ID, pTbl.Rows[2].Ref.ID, pTbl.Rows[3].Ref.ID}
	if strings.Join(gotPageTable, ",") != strings.Join(wantPages, ",") {
		t.Fatalf("project.pages.table order = %v, want newest-first %v", gotPageTable, wantPages)
	}

	// 2. Documents left-nav AND project.documents.table strictly newest-at-top (docNew -> docMid -> docOld).
	wantDocs := []string{docNew.ID, docMid.ID, docOld.ID}
	if got := navChildIDs("documents"); strings.Join(got, ",") != strings.Join(wantDocs, ",") {
		t.Fatalf("documents nav children = %v, want newest-first %v", got, wantDocs)
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectSectionSelect, Args: map[string]any{"section": "documents"}, Actor: User}})
	_ = d.Frame()
	dTbl := a.nav.tables[projectDocumentsTable]
	if dTbl == nil || len(dTbl.Rows) != 3 {
		t.Fatalf("expected 3 rows in documents table, got %+v", dTbl)
	}
	gotDocTable := []string{dTbl.Rows[0].Ref.ID, dTbl.Rows[1].Ref.ID, dTbl.Rows[2].Ref.ID}
	if strings.Join(gotDocTable, ",") != strings.Join(wantDocs, ",") {
		t.Fatalf("project.documents.table order = %v, want newest-first %v", gotDocTable, wantDocs)
	}

	// 3. Updating docOld bumps it to the top by UpdatedAt descending.
	time.Sleep(2 * time.Millisecond)
	if _, _, err := store.Patch(data.PatchInput{Ref: docOld.Ref(), Fields: map[string]any{"body": "v1-updated"}}, User); err != nil {
		t.Fatal(err)
	}
	a.viewMemo.gen++
	wantDocsAfterPatch := []string{docOld.ID, docNew.ID, docMid.ID}
	if got := navChildIDs("documents"); strings.Join(got, ",") != strings.Join(wantDocsAfterPatch, ",") {
		t.Fatalf("documents nav after update = %v, want %v", got, wantDocsAfterPatch)
	}

	// 4. Notes and Commands strictly newest-at-top in nav and tables.
	if got := navChildIDs("notes"); strings.Join(got, ",") != noteNew.ID+","+noteOld.ID {
		t.Fatalf("notes nav children = %v, want [%s, %s]", got, noteNew.ID, noteOld.ID)
	}
	if got := navChildIDs("commands"); strings.Join(got, ",") != cmdNew.ID+","+cmdOld.ID {
		t.Fatalf("commands nav children = %v, want [%s, %s]", got, cmdNew.ID, cmdOld.ID)
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectSectionSelect, Args: map[string]any{"section": "notes"}, Actor: User}})
	_ = d.Frame()
	if nTbl := a.nav.tables[projectNotesTable]; nTbl == nil || len(nTbl.Rows) != 2 || nTbl.Rows[0].Ref.ID != noteNew.ID {
		t.Fatalf("project.notes.table not newest-first: %+v", nTbl)
	}
}

func homeStarredGridOn(t *testing.T, f *homeDashboardFixture, on bool) {
	t.Helper()
	f.app.cfg.userSettings[SetProjectsHomeStarredGrid] = on
	f.app.reloadSettings()
	f.app.applySettings()
	f.driver.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectSectionSelect, Args: map[string]any{"section": "home"}, Actor: User}})
}

func TestProjectHomeStarredGridAndTypeCards(t *testing.T) {
	f := setupHomeDashboardFixture(t)
	a, d := f.app, f.driver
	d.Keys("5", "enter")
	homeStarredGridOn(t, f, true)

	// Nothing starred: no starred grid, one capped KindScroll card per non-empty type.
	root := a.View(a.State())
	if root.Find(views.ProjectHomeStarredGridID) != nil {
		t.Fatal("starred grid drawn with nothing starred")
	}
	for _, key := range []string{"panes", "tasks", "lanes", "documents", "notes", "questions"} {
		card := root.Find(views.ProjectHomeCardPrefix + key)
		if card == nil {
			t.Fatalf("missing %s card", key)
		}
		scroll := card.Find(views.ProjectHomeCardPrefix + key + ".scroll")
		if scroll == nil || scroll.Kind != ui.KindScroll || scroll.Box.FixedH == 0 || scroll.Box.FixedH > defaultHomeCardMaxHeight {
			t.Fatalf("%s card scroll = %+v, want a capped KindScroll", key, scroll)
		}
		if card.Facts["kind"] == "" || card.Facts["count"] == 0 || card.Facts["homeCard"] != true {
			t.Fatalf("%s card facts = %v", key, card.Facts)
		}
	}
	if root.Find(views.ProjectHomeCardPrefix+"commands") != nil {
		t.Fatal("empty commands type drew a card")
	}

	// Star records of three kinds: the grid groups them by kind in 3 columns.
	for _, rec := range []data.Record{f.paneIdle, f.lane, f.agentNote} {
		if _, _, err := f.store.Star(rec.Ref(), User); err != nil {
			t.Fatal(err)
		}
	}
	homeStarredGridOn(t, f, true)
	root = a.View(a.State())
	grid := root.Find(views.ProjectHomeStarredGridID + ".grid")
	if grid == nil || grid.Kind != ui.KindGrid || grid.Cols != views.ProjectHomeStarredColumns {
		t.Fatalf("starred grid = %+v, want a %d-column KindGrid", grid, views.ProjectHomeStarredColumns)
	}
	var kinds []string
	for _, cell := range grid.Children {
		kinds = append(kinds, cell.Facts["kind"].(string))
	}
	if strings.Join(kinds, ",") != "pane,lane,note" {
		t.Fatalf("starred grid kinds = %v, want pane,lane,note", kinds)
	}
	starredPane := grid.Find(views.ProjectHomeItemPrefix + "starred.panes." + f.paneIdle.ID)
	if starredPane == nil || !starredPane.Focusable || starredPane.Facts["starred"] != true {
		t.Fatalf("starred pane item = %+v", starredPane)
	}
	if !strings.Contains(d.Frame(), "Starred (3)") {
		t.Fatalf("frame missing starred grid title:\n%s", d.Frame())
	}
}

func TestProjectHomeStarredGridOptOut(t *testing.T) {
	f := setupHomeDashboardFixture(t)
	a, d := f.app, f.driver
	d.Keys("5", "enter")
	if _, _, err := f.store.Star(f.lane.Ref(), User); err != nil {
		t.Fatal(err)
	}
	homeStarredGridOn(t, f, false)
	root := a.View(a.State())
	if root.Find(views.ProjectHomeStarredGridID) != nil || root.Find(views.ProjectHomeCardPrefix+"lanes") != nil {
		t.Fatal("projects.homeStarredGrid=false still draws the starred grid or type cards")
	}
	if !strings.Contains(d.Frame(), "UNANSWERED DECISIONS") {
		t.Fatalf("opt-out did not restore the previous Home dashboard:\n%s", d.Frame())
	}
}
