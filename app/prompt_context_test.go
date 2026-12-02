package app

import (
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

// newPromptContextApp seeds a project with an official, a pinned and a plain
// context item and a raw child task, and returns the app over it.
func newPromptContextApp(t *testing.T) (*App, data.Record, data.Record) {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	seed := core.Actor{Kind: "system", ID: "seed"}
	proj, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Portal"}}, seed)
	if err != nil {
		t.Fatal(err)
	}
	child, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "raw idea", "parent": proj.Ref(), data.FieldReadiness: data.ReadinessRaw}}, seed)
	if err != nil {
		t.Fatal(err)
	}
	for title, fields := range map[string]map[string]any{
		"OfficialDoc": {"official": true},
		"PinnedDoc":   {"pinned": true},
		"PlainDoc":    {},
	} {
		f := map[string]any{"title": title, "value": "https://example.com/" + title, "task": proj.Ref()}
		for k, v := range fields {
			f[k] = v
		}
		rec, _, err := store.Create(data.CreateInput{Kind: data.KindContext, Fields: f}, seed)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Relate(data.RelateInput{From: proj.Ref(), Kind: data.RelContext, To: rec.Ref()}, seed); err != nil {
			t.Fatal(err)
		}
	}
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a, *proj, *child
}

// Every inventoried app path that builds an agent-starting prompt carries the
// shared prompt-context block (official + pinned by default, never plain).
func TestAgentPromptPathsCarryPromptContext(t *testing.T) {
	a, proj, child := newPromptContextApp(t)
	paths := map[string]func() string{
		"dispatch picker (new agent)": func() string { return a.withAgentPromptContext("work", proj.ID, true) },
		"thread handoff": func() string {
			th := data.AgentThread{TaskID: child.ID, ProjectID: proj.ID, Title: "raw idea"}
			return a.buildThreadDispatchPrompt(th, "reply", true, data.Record{Kind: data.KindPane, ID: "p1"})
		},
		"project agent spawn": func() string { return a.buildProjectDefaultContext(proj.ID) },
		"refiner": func() string {
			d, _, err := a.composeRefiner(proj.ID, []core.Ref{child.Ref()})
			if err != nil {
				t.Fatal(err)
			}
			return d.Prompt
		},
		"task queue dispatch": func() string {
			items := queueTwoTasks(t, a, proj)
			return a.composeQueuePrompt("", data.FormatAgentQueuePrompt(items, ""))
		},
	}
	for name, build := range paths {
		t.Run(name, func(t *testing.T) {
			got := build()
			if strings.Count(got, data.PromptContextHeading) != 1 || !strings.Contains(got, "OfficialDoc") || !strings.Contains(got, "PinnedDoc") || strings.Contains(got, "PlainDoc") {
				t.Fatalf("%s prompt:\n%s", name, got)
			}
		})
	}
}

// One case per agents.promptContext value, plus the include flag off.
func TestAgentPromptContextSettingValues(t *testing.T) {
	cases := []struct {
		set           string
		include       bool
		official, pin bool
	}{
		{set: "official+pinned+starred", include: true, official: true, pin: true},
		{set: "official", include: true, official: true},
		{set: "none", include: true},
		{set: "official+pinned+starred", include: false},
	}
	for _, tc := range cases {
		a, proj, _ := newPromptContextApp(t)
		setSettingForTest(t, a, SetAgentsPromptContext, tc.set)
		got := a.withAgentPromptContext("work", proj.ID, tc.include)
		if strings.Contains(got, "OfficialDoc") != tc.official || strings.Contains(got, "PinnedDoc") != tc.pin || !strings.HasSuffix(got, "work") {
			t.Fatalf("set %q include %v prompt:\n%s", tc.set, tc.include, got)
		}
	}
}

// queueTwoTasks flags two tasks of proj for agents and returns their queue
// items, hydrated the way the dispatch paths hydrate them.
func queueTwoTasks(t *testing.T, a *App, proj data.Record) []data.AgentQueueItem {
	t.Helper()
	for _, title := range []string{"fix login", "fix logout"} {
		if _, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": title, "parent": proj.Ref(), "forAgent": true}}, User); err != nil {
			t.Fatal(err)
		}
	}
	include := true
	items, err := a.Store.QueryAgentQueue(data.AgentQueueFilter{ProjectID: proj.ID, Status: data.AgentStatusQueued, IncludeSubtree: true, IncludeProjectContext: &include, ContextSet: a.promptContextSet()})
	if err != nil || len(items) != 2 {
		t.Fatalf("queue items = %d, %v", len(items), err)
	}
	return items
}

// A queue dispatch of two tasks tells the agent it orchestrates the batch and
// groups related tasks before dispatching subagents (the queue_orchestration
// segment, data in prompt_segment_defaults.json), and carries the context
// block.
func TestQueueDispatchOrchestratorSegment(t *testing.T) {
	a, proj, _ := newPromptContextApp(t)
	items := queueTwoTasks(t, a, proj)
	in, err := a.Store.QueueDispatchInput("", items, data.DispatchTargetSpec{IncludeProjectContext: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	got := a.buildQueueDispatchPrompt(in)
	seg, _ := a.AgentCatalogs().Segments.Get(agentcfg.DefaultQueueDispatchSegment)
	for _, want := range []string{seg.Instructions, "group related tasks", data.PromptContextHeading, "OfficialDoc", "fix login", "fix logout"} {
		if !strings.Contains(got, want) {
			t.Fatalf("queue prompt missing %q:\n%s", want, got)
		}
	}
}
