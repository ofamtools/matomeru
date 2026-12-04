package app

import (
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/tree"
)

func TestWorkMarkGutterSettingAndFacts(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if _, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{
		"title": "Queued work", "agentStatus": data.AgentStatusQueued,
	}}, core.Actor{Kind: "system", ID: "test"}); err != nil {
		t.Fatal(err)
	}
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	tm := a.trees.indexModel(workTable)
	for _, tc := range []struct {
		on          bool
		glyph, tone string
		cols        string
		modelCols   int
	}{{true, "", "", " ◆◎    ", 7}, {false, "", "", "◇   ", 0}, {true, "", "", " ◆◎    ", 7}} {
		// work.markGutter off: the rule glyph leads the shared flag gutter.
		setSettingForTest(t, a, SetWorkMarkGutter, tc.on)
		a.applySettings()
		a.syncTreeModel(tm, data.KindTask, workTable)
		if len(tm.Nodes) != 1 {
			t.Fatalf("nodes = %+v", tm.Nodes)
		}
		nd := tm.Nodes[0]
		if nd.Gutter != tc.glyph || nd.GutterTone != tc.tone || gutterText(nd) != tc.cols || tm.GutterCols != tc.modelCols {
			t.Fatalf("on=%v: gutter=%q tone=%q columns=%q (model %d), want %q %q %q", tc.on, nd.Gutter, nd.GutterTone, gutterText(nd), tm.GutterCols, tc.glyph, tc.tone, tc.cols)
		}
		if nd.Facts["readiness"] != data.ReadinessRefined || nd.Facts["refinementMark"] != "ready" || nd.Facts["pipelineMark"] != "queued" || nd.Facts["needsAttention"] != false {
			t.Fatalf("granular facts = %+v", nd.Facts)
		}
		if nd.Facts["workMark"] != "queued" || nd.Facts["workMarkLabel"] != "Queued" || nd.Facts["workMarkUnreviewed"] != false {
			t.Fatalf("work mark facts = %+v", nd.Facts)
		}
	}
}

func TestWorkMarkInputFromStoredFacts(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		fields    map[string]any
		lanes     []data.LaneState
	}{
		{name: "readiness", key: "raw", fields: map[string]any{data.FieldReadiness: data.ReadinessRaw}},
		{name: "attention", key: "needs-you", fields: map[string]any{"agentStatus": data.AgentStatusNeedsYou}},
		{name: "queue ref", key: "queued", fields: map[string]any{data.FieldQueue: core.Ref{Kind: data.KindQueue, ID: "q"}}},
		{name: "named queue", key: "queued", fields: map[string]any{data.FieldQueueName: "review"}},
		{name: "default queue", key: "ready", fields: map[string]any{data.FieldQueueName: "default"}},
		{name: "explicit queued default", key: "queued", fields: map[string]any{data.FieldQueueName: "default", "agentStatus": data.AgentStatusQueued}},
		{name: "sent", key: "sent", fields: map[string]any{"agentStatus": data.AgentStatusQueued, "agentDispatchedAt": "2026-11-29T12:00:00Z"}},
		{name: "queued without stamp", key: "queued", fields: map[string]any{"agentStatus": data.AgentStatusQueued}},
		{name: "agent working without lane", key: "running", fields: map[string]any{"agentStatus": data.AgentStatusWorking}},
		{name: "done with historical stamp", key: "done", fields: map[string]any{"workStatus": "done", "agentStatus": data.AgentStatusQueued, "agentDispatchedAt": "2026-11-29T12:00:00Z"}},
		{name: "finished agent historical stamp", key: "ready", fields: map[string]any{"workStatus": "todo", "agentStatus": data.AgentStatusDone, "agentDispatchedAt": "2026-11-29T12:00:00Z"}},
		{name: "running", key: "running", fields: map[string]any{"agentStatus": data.AgentStatusQueued, "agentDispatchedAt": "2026-11-29T12:00:00Z"}, lanes: []data.LaneState{{Status: "running"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := workMarkInput(data.Record{Fields: tc.fields}, tc.lanes)
			if got := data.DeriveWorkMark(input); got.Key != tc.key {
				t.Fatalf("mark = %+v, want %s", got, tc.key)
			}
			if tc.key == "running" && input.Dispatched {
				t.Fatal("running lane should clear dispatched input")
			}
		})
	}
}

func TestWorkMarkUnreviewedBadgeSetting(t *testing.T) {
	a := &App{cfg: newConfigController()}
	for _, tc := range []struct {
		on, reviewed bool
		wantBadges   int
	}{{true, false, 1}, {false, false, 0}, {true, true, 0}} {
		setting := []byte(`{"work.unreviewedDoneDot":false}`)
		if tc.on {
			setting = nil
		}
		a.cfg.Settings, _ = config.LoadSettings(setting, DefaultSettings())
		rec := data.Record{Fields: map[string]any{"workStatus": "done"}}
		if tc.reviewed {
			rec.Fields[data.FieldOwnerReviewedAt] = "2026-11-29T12:00:00Z"
		}
		nd := tree.Node{}
		a.applyWorkMark(rec, &nd, nil)
		if gutterText(nd) != " ◆✓    " || len(nd.Badges) != tc.wantBadges || nd.Facts["workMarkUnreviewed"] != !tc.reviewed {
			t.Fatalf("on=%v reviewed=%v: node = %+v", tc.on, tc.reviewed, nd)
		}
		if tc.wantBadges == 1 && nd.Badges[0] != (ui.Badge{Text: data.WorkUnreviewedGlyph, Tone: "work.mark.done"}) {
			t.Fatalf("badge = %+v", nd.Badges)
		}
	}
}

func TestWorkMarkLaneCacheFollowsStoreRevision(t *testing.T) {
	s, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	actor := core.Actor{Kind: "system", ID: "test"}
	lane, _, err := s.Create(data.CreateInput{Kind: data.KindLane, Fields: map[string]any{
		"title": "Worker", "task": core.Ref{Kind: data.KindTask, ID: "task"}, "laneStatus": "running",
	}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{Store: s}
	rec := data.Record{ID: "task"}
	for _, status := range []string{"running", "review"} {
		if _, _, err := s.Patch(data.PatchInput{Ref: lane.Ref(), Fields: map[string]any{"laneStatus": status}}, actor); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			nd := tree.Node{}
			a.applyWorkMark(rec, &nd, a.workMarkLaneStates())
			want := "running"
			if status == "review" {
				want = "ready"
			}
			if nd.Facts["workMark"] != want {
				t.Fatalf("lane %s: facts = %+v", status, nd.Facts)
			}
		}
	}
}

func TestWorkMarkDefaultThemeAndOverlay(t *testing.T) {
	a := &App{cfg: newConfigController()}
	for _, name := range ThemeNames() {
		a.cfg.Settings, _ = config.LoadSettings(nil, map[string]any{SetTheme: name})
		theme := a.theme()
		// Every mark's tone is theme data naming one of the theme's colours,
		// so each theme colours the gutter from its own palette.
		for _, mark := range data.WorkMarkCatalog() {
			got, ok := theme.Tones[mark.Tone]
			if !ok || got.Fg == "" || theme.Color(got.Fg) == "" || theme.Color(got.Fg) != theme.Tone(mark.Tone).Fg {
				t.Errorf("theme %s: %s = %+v, want a tone naming a theme colour", name, mark.Tone, got)
			}
		}
	}
	a.cfg.themeOverlay = []byte(`{"tones":{"work.mark.running":{"fg":"#123456"}}}`)
	if got := a.theme().Tones["work.mark.running"].Fg; got != "#123456" {
		t.Fatalf("theme overlay color = %s", got)
	}
}

// gutterText is a row's gutter columns as drawn while unfolded, one rune per
// column.
func gutterText(nd tree.Node) string {
	out := ""
	for _, cell := range nd.Gutters {
		out += cell.Glyph
	}
	return out
}
