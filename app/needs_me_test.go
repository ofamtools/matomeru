package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
)

func makeNeedsMeRecord(t *testing.T, s *data.Store, kind string, fields map[string]any) *data.Record {
	t.Helper()
	rec, _, err := s.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestWorkTaskIdeasPageAndSettings(t *testing.T) {
	a, d, s := newIdeasApp(t)
	task := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "Task idea", "description": "Original words", data.FieldReadiness: data.ReadinessIdea})
	if _, err := s.CaptureIdea(data.IdeaCaptureInput{Title: "Concept idea"}, User); err != nil {
		t.Fatal(err)
	}
	d.Keys("g", "I")
	if f := ideasFacts(t, a); f["count"] != 2 {
		t.Fatalf("combined Ideas = %v", f)
	}
	d.Keys("j")
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdWorkIdeaMark, Actor: User}})
	got, _ := s.Get(task.Ref())
	if data.Readiness(*got) != data.ReadinessRaw {
		t.Fatalf("focused task mark = %+v, %s", got, a.Status())
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdWorkIdeaMark, Args: map[string]any{"id": task.ID}, Actor: User}})
	selectRow(a.ideas.list, data.RefText(task.Ref()))
	d.Keys("P")
	if f := ideasFacts(t, a); f["count"] != 1 {
		t.Fatalf("promotion did not hide source = %v (%s)", f, a.Status())
	}
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdIdeasPromotedToggle, Actor: User}})
	if f := ideasFacts(t, a); f["count"] != 2 {
		t.Fatalf("promoted toggle = %v", f)
	}
	if !strings.Contains(d.Frame(), "including promoted") {
		t.Fatal("promoted filter not indicated")
	}
	root := a.View(a.State())
	if root.Find(views.NeedsMeStripID) == nil {
		t.Fatal("strip default missing")
	}
	a.cfg.userSettings[SetWorkTaskIdeas] = false
	a.cfg.userSettings[SetWorkNeedsMeStrip] = false
	a.reloadSettings()
	a.viewMemo.gen++
	if f := ideasFacts(t, a); f["count"] != 1 {
		t.Fatalf("task Ideas opt-out = %v", f)
	}
	root = a.View(a.State())
	if root.Find(views.NeedsMeStripID) != nil {
		t.Fatal("strip opt-out ignored")
	}
}

func TestNeedsMeProjectLoader(t *testing.T) {
	a, _, s := newIdeasApp(t)
	project := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "Project"})
	task := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "Task", "parent": project.Ref()})
	other := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "Other project"})
	question := makeNeedsMeRecord(t, s, data.KindQuestion, map[string]any{"prompt": "Linked question"})
	if _, _, err := s.Relate(data.RelateInput{From: task.Ref(), Kind: data.RelAbout, To: question.Ref()}, User); err != nil {
		t.Fatal(err)
	}
	makeNeedsMeRecord(t, s, data.KindQuestion, map[string]any{"prompt": "Elsewhere", "task": other.Ref()})
	lane := makeNeedsMeRecord(t, s, data.KindLane, map[string]any{"title": "Review", "laneStatus": "review"})
	if _, _, err := s.Relate(data.RelateInput{From: lane.Ref(), Kind: data.RelTrack, To: task.Ref()}, User); err != nil {
		t.Fatal(err)
	}
	pane := makeNeedsMeRecord(t, s, data.KindPane, map[string]any{"title": "Claimed", "runStatus": "needs_you"})
	if _, _, err := s.Relate(data.RelateInput{From: lane.Ref(), Kind: data.RelClaim, To: pane.Ref()}, User); err != nil {
		t.Fatal(err)
	}
	entries, err := a.loadNeedsMe(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("scoped entries = %+v", entries)
	}
	for _, ref := range []core.Ref{question.Ref(), lane.Ref(), pane.Ref()} {
		if !slices.ContainsFunc(entries, func(e data.NeedsMeEntry) bool { return e.Ref == ref }) {
			t.Fatalf("missing %v: %+v", ref, entries)
		}
	}
	all, err := a.loadNeedsMe("")
	if err != nil || len(all) != 4 {
		t.Fatalf("global entries = %+v, %v", all, err)
	}
	a.setPinnedProject(project.ID)
	a.cfg.userSettings[SetScopeModeDefault] = ScopeModeProject
	a.reloadSettings()
	// Scope's live override is set through its ordinary verb.
	a.scopeSet(a.State(), core.Command{Args: map[string]any{"mode": ScopeModeProject}})
	if got := a.workProjectScope(a.State()); got != project.ID {
		t.Fatalf("project scope = %q", got)
	}
}

func TestNeedsMeNextTargetsAndBinding(t *testing.T) {
	a, d, s := newIdeasApp(t)
	task := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "Task"})
	question := makeNeedsMeRecord(t, s, data.KindQuestion, map[string]any{"prompt": "Choose", "task": task.Ref()})
	// The pane is in the task's project: the Portal the question opens on
	// scopes the next g e to that project.
	pane := makeNeedsMeRecord(t, s, data.KindPane, map[string]any{"title": "Agent", "runStatus": "needs_you", "task": task.Ref()})
	lanePane := makeNeedsMeRecord(t, s, data.KindPane, map[string]any{"title": "Reviewer"})
	lane := makeNeedsMeRecord(t, s, data.KindLane, map[string]any{"title": "Review", "task": task.Ref(), "laneStatus": "review"})
	if _, _, err := s.Relate(data.RelateInput{From: lane.Ref(), Kind: data.RelClaim, To: lanePane.Ref()}, User); err != nil {
		t.Fatal(err)
	}
	// A question with no page opens at its fallback: its project's Portal,
	// Questions section, with the question selected.
	d.Keys("g", "I", "g", "e")
	if ref, ok := a.subject(a.State(), core.Command{}); !ok || ref != question.Ref() || a.State().ActivePage != projectTabID(task.ID) {
		t.Fatalf("first jump = %v %v on %q (%s)", ref, ok, a.State().ActivePage, a.Status())
	}
	// The pane is in the task's project: it opens inline in that Portal.
	d.Keys("g", "e")
	if got := a.activeChildPaneID(a.State()); got != pane.ID {
		t.Fatalf("pane jump = %q, want %q (%s)", got, pane.ID, a.Status())
	}
	d.Keys("g", "e")
	if got := a.selectedRailPaneID(); got != lanePane.ID {
		t.Fatalf("lane pane jump = %q, want %q", got, lanePane.ID)
	}
	d.Keys("g", "e")
	if ref, ok := a.subject(a.State(), core.Command{}); !ok || ref != question.Ref() {
		t.Fatalf("wrapped jump = %v %v", ref, ok)
	}
	entries := []data.NeedsMeEntry{{Ref: task.Ref()}, {Ref: pane.Ref(), TargetID: pane.ID}}
	if got := nextNeedsMeIndex(entries, core.Ref{}); got != 1 {
		t.Fatalf("did not skip missing target: %d", got)
	}
	for _, b := range DefaultBindings() {
		if b.Mode == ModeNormal && strings.Join(b.Keys, " ") == WorkNeedsMeKey && b.Command != CmdWorkNeedsMeNext {
			t.Fatalf("key collision: %+v", b)
		}
	}
	if !slices.ContainsFunc(DefaultBindings(), func(b core.Binding) bool {
		return b.Mode == ModeNormal && strings.Join(b.Keys, " ") == "N" && b.Command == views.CmdNew
	}) {
		t.Fatal("N new note binding lost")
	}
	report, err := CheckBindings("")
	if err != nil || len(report.Errors) > 0 {
		t.Fatalf("bindings: %+v %v", report.Errors, err)
	}
	for _, id := range []string{CmdWorkIdeaMark, CmdWorkIdeaPromote, CmdWorkNeedsMeNext, CmdWorkMarkReviewed} {
		if !slices.ContainsFunc(CommandSpecs(), func(sp core.CommandSpec) bool { return sp.ID == id }) {
			t.Fatalf("palette missing %s", id)
		}
	}
}

func TestWorkMarkReviewedBatchUndo(t *testing.T) {
	a, d, s := newIdeasApp(t)
	first := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "First", "workStatus": "done"})
	second := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "Second", "workStatus": "done"})
	d.Send(core.CommandEvent{Command: core.Command{ID: CmdWorkMarkReviewed, Args: map[string]any{"ids": []string{first.ID, second.ID}}, Actor: User}})
	for _, ref := range []core.Ref{first.Ref(), second.Ref()} {
		rec, _ := s.Get(ref)
		if !data.IsOwnerReviewed(*rec) {
			t.Fatalf("not reviewed: %v (%s)", ref, a.Status())
		}
	}
	if _, err := s.UndoLast(User); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []core.Ref{first.Ref(), second.Ref()} {
		rec, _ := s.Get(ref)
		if data.IsOwnerReviewed(*rec) {
			t.Fatalf("undo left reviewed: %v", ref)
		}
	}
}

func TestNeedsMeQuestionTargetsExactCard(t *testing.T) {
	a, _, s := newIdeasApp(t)
	task := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "Task"})
	pane := makeNeedsMeRecord(t, s, data.KindPane, map[string]any{"title": "Agent", "task": task.Ref()})
	for _, id := range []string{"older-question", "newer-question"} {
		_, err := a.Router.Ask(User, mcpui.AskArgs{Pane: pane.ID, Task: task.ID, ID: id, Title: id, Choices: []mcpui.Choice{{ID: "pick", Label: "Choose this"}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	questions, err := s.Query(data.Query{Kind: data.KindQuestion})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range questions.Items {
		if q.Text("cardId") != "older-question" {
			continue
		}
		next := a.openNeedsMeEntry(a.State(), data.NeedsMeEntry{Title: q.Text("prompt"), TargetKind: data.KindQuestion, TargetID: q.ID})
		if next.ActiveFrame().FocusID != "older-question" {
			t.Fatalf("focused %q, want exact older card", next.ActiveFrame().FocusID)
		}
	}
}

func TestNeedsMeLoadCachedPerRevision(t *testing.T) {
	a, _, s := newIdeasApp(t)
	makeNeedsMeRecord(t, s, data.KindQuestion, map[string]any{"prompt": "Q", "task": makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "T"}).Ref()})
	first, err := a.loadNeedsMe("")
	if err != nil || len(first) != 1 {
		t.Fatalf("first = %+v, %v", first, err)
	}
	needsMeCache.Lock()
	before := needsMeCache.loads
	needsMeCache.Unlock()
	second, err := a.loadNeedsMe("")
	if err != nil || len(second) != 1 {
		t.Fatalf("second = %+v, %v", second, err)
	}
	needsMeCache.Lock()
	after := needsMeCache.loads
	needsMeCache.Unlock()
	if after != before {
		t.Fatalf("store re-read at same revision: loads %d -> %d", before, after)
	}
	makeNeedsMeRecord(t, s, data.KindLane, map[string]any{"title": "L", "laneStatus": "review"})
	third, err := a.loadNeedsMe("")
	if err != nil || len(third) != 2 {
		t.Fatalf("after write = %+v, %v", third, err)
	}
}
