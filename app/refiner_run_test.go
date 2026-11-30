package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/harness"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

func TestRefinerRunUsesConfiguredHandoff(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{
		"refiner.agentProfile":"test-refiner", "refiner.promptSegment":"test-segment"
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := agentcfg.SaveAgentProfileFile(agentcfg.AgentProfilesPath(dir), agentcfg.AgentProfileFile{
		Profiles: map[string]agentcfg.AgentProfile{"test-refiner": {Harness: "test-harness", Model: "test-model", PromptPrefix: "Profile prefix"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := agentcfg.SavePromptSegmentFile(agentcfg.PromptSegmentsPath(dir), agentcfg.PromptSegmentFile{
		Segments: map[string]agentcfg.PromptSegment{"test-segment": {Instructions: "Segment instruction", PromptTemplate: "Handoff begins\n{{prompt}}"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := harness.SaveFile(filepath.Join(dir, "harnesses.json"), harness.FileConfig{
		Harnesses: map[string]harness.HarnessConfig{"test-harness": {Name: "test-harness", Command: []string{"test-agent"}, ModelFlag: "--choose-model"}},
	}); err != nil {
		t.Fatal(err)
	}
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	create := func(kind string, fields map[string]any) *data.Record {
		t.Helper()
		record, _, err := store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	project := create(data.KindTask, map[string]any{"title": "Test project"})
	raw := create(data.KindTask, map[string]any{
		"title": "Raw title", "description": "Raw text\nSecond line", "parent": project.Ref(), data.FieldReadiness: data.ReadinessRaw,
	})
	other := create(data.KindTask, map[string]any{
		"title": "Other raw title", "parent": project.Ref(), data.FieldReadiness: data.ReadinessRaw,
	})
	create(data.KindTask, map[string]any{"title": "Private idea", "parent": project.Ref(), data.FieldReadiness: data.ReadinessIdea})
	create(data.KindTask, map[string]any{"title": "Legacy row", "parent": project.Ref()})
	feature := create(data.KindConcept, map[string]any{
		"title": "Feature candidate", data.FieldConceptStatus: data.ConceptStatusActive, "project": project.Ref(),
	})
	create(data.KindConcept, map[string]any{"title": "Different project feature", data.FieldConceptStatus: data.ConceptStatusActive})
	a, err := New(store, Options{ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	projectDispatch, count, err := a.composeRefiner(project.ID, nil)
	if err != nil || count != 2 || !strings.Contains(projectDispatch.Prompt, other.ID) {
		t.Fatalf("project dispatch: count %d, prompt %q, error %v", count, projectDispatch.Prompt, err)
	}
	driver := NewDriver(a, 120, 32)
	ref := raw.Ref()
	driver.Send(core.CommandEvent{Command: core.Command{ID: cmdRefinerRun, Target: &ref, Actor: User}})
	panes, err := store.Query(data.Query{Kind: data.KindPane})
	if err != nil || len(panes.Items) != 1 {
		t.Fatalf("refiner.run did not create an agent: %+v, %v", panes.Items, err)
	}
	pane := panes.Items[0]
	if pane.Text("harness") != "test-harness" || pane.Text(dispatchPaneModelField) != "test-model" {
		t.Fatalf("refiner ran with %+v", pane.Fields)
	}
	prompt := strings.Join(a.panes.queuedPrompts[pane.ID], "\n")
	for _, want := range []string{"Profile prefix", "Segment instruction", "Handoff begins", raw.ID, project.ID, "Raw title", `Raw text\nSecond line`, feature.ID, "Feature candidate"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("handoff lacks %q: %s", want, prompt)
		}
	}
	for _, excluded := range []string{other.ID, "Private idea", "Legacy row", "Different project feature", "mtm refiner propose"} {
		if strings.Contains(prompt, excluded) {
			t.Errorf("handoff included %q: %s", excluded, prompt)
		}
	}
}

func TestRefinerRawOutlineCapture(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	prior, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Existing task"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(store, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	enableLegacyPagesForTest(a, SpacePanes)
	d := NewDriver(a, 120, 32)
	d.Keys("2")
	for _, tc := range []struct {
		key, title, want string
	}{
		{"o", strings.TrimSpace(strings.Repeat("short ", 30)), data.ReadinessRefined},
		{"o", strings.TrimSpace(strings.Repeat("long ", 31)), data.ReadinessRaw},
		{"b", "Short clean slate capture", data.ReadinessRaw},
	} {
		d.Keys(tc.key)
		d.Type(tc.title)
		d.Keys("esc")
		rec, err := store.GetByField(data.KindTask, "title", tc.title)
		if err != nil || data.Readiness(*rec) != tc.want {
			t.Fatalf("outline %s capture readiness wanted %q, got %+v, error %v", tc.key, tc.want, rec, err)
		}
	}
	rec, err := store.Get(prior.Ref())
	if err != nil || rec.Text(data.FieldReadiness) != "" || rec.IsArchived() {
		t.Fatalf("legacy task was changed: %+v, %v", rec, err)
	}
}
