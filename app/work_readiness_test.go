package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

func TestTaskEditFormEditsReadiness(t *testing.T) {
	a, d, s := newIdeasApp(t)
	setSettingForTest(t, a, SetEditSurface, EditSurfaceForm) // e opens the edit form
	task := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "Legacy task"})
	ref := task.Ref()
	d.Send(core.CommandEvent{Command: core.Command{ID: views.CmdEdit, Target: &ref}})
	rf := a.activeRecordForm()
	if rf == nil {
		t.Fatalf("no edit form, modal=%q", a.Modal())
	}
	fm := rf.Model()
	i := slices.IndexFunc(fm.Specs, func(f core.ParamSpec) bool { return f.Name == data.FieldReadiness })
	if i < 0 || !slices.Equal(fm.Specs[i].Enum, []string{data.ReadinessIdea, data.ReadinessRaw, data.ReadinessProposed, data.ReadinessRefined}) {
		t.Fatalf("edit form has no readiness enum field: %+v", fm.Specs)
	}
	fm.SetValue(data.FieldReadiness, data.ReadinessRaw)
	d.Keys("ctrl+s")
	if got, _ := s.Get(ref); got == nil || data.Readiness(*got) != data.ReadinessRaw {
		t.Fatalf("readiness after save = %+v (%s)", got, a.Status())
	}
}

func TestTaskRecordActionsOfferRefinerAndReadiness(t *testing.T) {
	a, d, s := newIdeasApp(t)
	task := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "Legacy task"})
	ref := task.Ref()
	var ids []string
	for _, item := range a.recordActionItems(a.State(), ref) {
		ids = append(ids, item.ID)
	}
	for _, id := range []string{cmdRefinerRun, cmdRefinerReview, CmdWorkReadinessCycle} {
		if !slices.Contains(ids, id) {
			t.Errorf("record actions on a task lack %s: %v", id, ids)
		}
	}
	// The verb steps refined -> raw -> idea -> refined, and sets one outright.
	run := func(args map[string]any) string {
		t.Helper()
		d.Send(core.CommandEvent{Command: core.Command{ID: CmdWorkReadinessCycle, Target: &ref, Args: args, Source: "record.actions", Actor: User}})
		got, _ := s.Get(ref)
		return data.Readiness(*got)
	}
	for _, want := range []string{data.ReadinessRaw, data.ReadinessIdea, data.ReadinessRefined} {
		if got := run(nil); got != want {
			t.Fatalf("cycle gave %s, want %s (%s)", got, want, a.Status())
		}
	}
	if got := run(map[string]any{"readiness": data.ReadinessProposed}); got != data.ReadinessProposed {
		t.Fatalf("explicit readiness gave %s (%s)", got, a.Status())
	}
	if got := run(map[string]any{"readiness": "bogus"}); got != data.ReadinessProposed || !strings.Contains(a.Status(), "unknown readiness") {
		t.Fatalf("bogus readiness: %s, status %q", got, a.Status())
	}
}

func TestRefinerRunOnNonRawTaskSaysHow(t *testing.T) {
	a, d, s := newIdeasApp(t)
	task := makeNeedsMeRecord(t, s, data.KindTask, map[string]any{"title": "Legacy task"})
	ref := task.Ref()
	d.Send(core.CommandEvent{Command: core.Command{ID: cmdRefinerRun, Target: &ref, Source: "record.actions", Actor: User}})
	for _, want := range []string{"this task is refined (not raw)", CmdWorkReadinessCycle} {
		if !strings.Contains(a.Status(), want) {
			t.Fatalf("status %q lacks %q", a.Status(), want)
		}
	}
}

func TestWorkMarkBadgeAndSameIconSettings(t *testing.T) {
	a := &App{cfg: newConfigController()}
	node := func(settings string, fields map[string]any) tree.Node {
		t.Helper()
		var raw []byte
		if settings != "" {
			raw = []byte(settings)
		}
		a.cfg.Settings, _ = config.LoadSettings(raw, DefaultSettings())
		rec := data.Record{Kind: data.KindTask, Fields: fields}
		nd := tree.Node{Icon: "○", IconTone: "state.planned", Facts: map[string]any{"agentStatus": rec.Text("agentStatus")}}
		a.applyWorkMark(rec, &nd, nil)
		return nd
	}
	for _, tc := range []struct {
		name, settings string
		fields         map[string]any
		badges         []ui.Badge
		gutter         string
	}{
		{name: "legacy task reads refined", badges: []ui.Badge{{Text: "ready", Tone: "work.mark.ready"}}, gutter: " ◆     "},
		{name: "raw", fields: map[string]any{data.FieldReadiness: data.ReadinessRaw}, badges: []ui.Badge{{Text: "raw", Tone: "work.mark.raw"}}, gutter: " ≈     "},
		{name: "idea", fields: map[string]any{data.FieldReadiness: data.ReadinessIdea}, badges: []ui.Badge{{Text: "idea", Tone: "work.mark.idea"}}, gutter: " ◇     "},
		{name: "named queue", fields: map[string]any{data.FieldQueueName: "review"}, badges: []ui.Badge{{Text: "queued", Tone: "work.mark.queued"}}, gutter: " ◆◎    "},
		{name: "agent badge already says queued", fields: map[string]any{"agentStatus": data.AgentStatusQueued}, gutter: " ◆◎    "},
		{name: "badge off", settings: `{"work.markBadge":false}`, fields: map[string]any{data.FieldReadiness: data.ReadinessRaw}, gutter: " ≈     "},
		{name: "columns chosen and ordered", settings: `{"work.gutterColumns":"pipeline, refinement"}`, fields: map[string]any{data.FieldQueueName: "review"}, badges: []ui.Badge{{Text: "queued", Tone: "work.mark.queued"}}, gutter: "◎◆"},
		{name: "no gutter", settings: `{"work.markGutter":false}`, badges: []ui.Badge{{Text: "ready", Tone: "work.mark.ready"}}, gutter: ""},
	} {
		nd := node(tc.settings, tc.fields)
		if !slices.Equal(nd.Badges, tc.badges) || gutterText(nd) != tc.gutter || nd.Icon != "○" {
			t.Errorf("%s: badges=%+v gutter=%q icon=%q, want %+v %q", tc.name, nd.Badges, gutterText(nd), nd.Icon, tc.badges, tc.gutter)
		}
	}
}
