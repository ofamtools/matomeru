package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/harness"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/picker"
)

func TestQueueAgentDefaults(t *testing.T) {
	profile := agentcfg.AgentProfile{Harness: "profile-harness", Model: "profile-model"}
	for _, tt := range []struct {
		name, pick, legacy string
		profile            agentcfg.AgentProfile
		harness, model     string
	}{
		{name: "dispatch-time harness", pick: "picked", legacy: "legacy", profile: profile, harness: "picked"},
		{name: "profile", legacy: "legacy", profile: profile, harness: "profile-harness", model: "profile-model"},
		{name: "legacy", legacy: "legacy", harness: "legacy"},
		{name: "disabled profile", legacy: "legacy", profile: agentcfg.AgentProfile{Harness: "disabled", Model: "disabled", Disabled: true}, harness: "legacy"},
		{name: "profile model with legacy harness", legacy: "legacy", profile: agentcfg.AgentProfile{Model: "model"}, harness: "legacy", model: "model"},
		{name: "defer to target default"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			harness, model := queueAgentDefaults(tt.pick, tt.profile, tt.legacy)
			if harness != tt.harness || model != tt.model {
				t.Fatalf("resolved (%q, %q), want (%q, %q)", harness, model, tt.harness, tt.model)
			}
		})
	}
}

func TestQueueAgentDispatchComposesCatalogPromptAndLaunchesProfileModel(t *testing.T) {
	dir := t.TempDir()
	writeQueueAgentCatalogs(t, dir)
	if err := harness.SaveFile(filepath.Join(dir, "harnesses.json"), harness.FileConfig{
		Harnesses: map[string]harness.HarnessConfig{"fixture-agent": {
			Command: []string{"fixture-agent", "--choose-model=old"}, ModelFlag: "--choose-model", PromptMode: harness.PromptModePositional,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	host := newDispatchCaptureHost()
	a, err := New(store, Options{ConfigDir: dir, DataDir: t.TempDir(), Host: host})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	f := &queueFixture{t: t, app: a, driver: NewDriver(a, 140, 40)}
	queue := f.mk(data.KindQueue, map[string]any{
		"title": "default", "defaultHarness": "claude",
		data.FieldQueueAgentProfile:   "fixture-profile",
		data.FieldQueuePromptSegment:  "fixture-segment",
		data.FieldQueuePromptOverride: "Queue-specific opening.",
	})
	task := f.mk(data.KindTask, map[string]any{"title": "Check fixture"})
	if _, err := store.AddTaskToQueue(task.ID, "", &queue, User); err != nil {
		t.Fatal(err)
	}

	f.driver.Keys("g", "q", "enter", "enter")
	if fm := a.activeForm(dispatchTargetFormID); fm == nil || fm.Model().Values["harness"] != "fixture-agent" {
		t.Fatalf("New Agent form did not select the queue's harness (modal %q)", a.Modal())
	}
	f.driver.Keys("ctrl+s")
	a.WaitBackground()
	paneRef, ok := f.get(task.Ref()).RefField("agentDispatchedPane")
	if !ok {
		t.Fatalf("task was not dispatched: %s", a.Status())
	}
	host.mu.Lock()
	cmd := host.openedCmds[paneRef.ID]
	host.mu.Unlock()
	if !strings.HasPrefix(cmd, "fixture-agent --choose-model fixture-model ") || strings.Contains(cmd, "--choose-model=old") {
		t.Fatalf("launch did not use the selected model: %s", cmd)
	}
	end := 0
	for _, part := range []string{"Profile opening.", "Segment instructions.", "Queue-specific opening.", "Segment template:", "# Queue Handoff", "task:" + task.ID, "Profile closing."} {
		at := strings.Index(cmd[end:], part)
		if at < 0 {
			t.Fatalf("missing or misplaced %q in launch command: %s", part, cmd)
		}
		end += at + len(part)
	}
}

func TestQueueAgentEditorAndChipSetting(t *testing.T) {
	f := setupQueueFixture(t)
	f.app.opts.ConfigDir = t.TempDir()
	writeQueueAgentCatalogs(t, f.app.opts.ConfigDir)
	f.driver.Keys("g", "q", "tab", "P")
	fm := f.app.activeForm(cmdQueueAgentEdit)
	if fm == nil {
		t.Fatalf("P did not open the queue editor (modal %q)", f.app.Modal())
	}
	for _, id := range []string{"fixture-profile", "fixture-segment"} {
		f.driver.Keys("p")
		pick := f.app.activePicker(cmdQueueAgentEdit + ".pick")
		if pick == nil {
			t.Fatalf("p did not open the picker for %q (modal %q)", id, f.app.Modal())
		}
		index := slices.IndexFunc(pick.Model().Items, func(item picker.Item) bool { return item.ID == id })
		if index < 0 {
			t.Fatalf("picker did not list %q from the loaded catalog", id)
		}
		pick.Model().SelectedIdx = index
		f.driver.Keys("enter", "j")
	}
	fm.SetValue(data.FieldQueueApprovalMode, data.QueueApprovalOnly)
	f.driver.Keys("ctrl+s")
	if rec := f.get(f.queue.Ref()); rec.Text(data.FieldQueueApprovalMode) != data.QueueApprovalOnly {
		t.Fatalf("editor did not save queue settings: %+v", rec.Fields)
	}

	const chip = "fixture-profile · fixture-segment · approval_only"
	for _, show := range []bool{true, false} {
		setSettingForTest(t, f.app, SetQueueShowAgentChip, show)
		root := f.app.View(f.app.State())
		strip := root.Find(views.QueueStripID)
		if strip == nil {
			t.Fatal("queue progress strip missing")
		}
		seen := slices.ContainsFunc(strip.Children, func(row ui.ViewNode) bool {
			return strings.Contains(data.Text(row.Props["text"]), chip)
		})
		if seen != show {
			t.Fatalf("chip visible = %v with setting %v: %+v", seen, show, strip.Children)
		}
	}
}

func writeQueueAgentCatalogs(t *testing.T, dir string) {
	t.Helper()
	if err := agentcfg.SaveAgentProfileFile(agentcfg.AgentProfilesPath(dir), agentcfg.AgentProfileFile{
		Profiles: map[string]agentcfg.AgentProfile{"fixture-profile": {
			Harness: "fixture-agent", Model: "fixture-model", PromptPrefix: "Profile opening.", PromptSuffix: "Profile closing.",
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := agentcfg.SavePromptSegmentFile(agentcfg.PromptSegmentsPath(dir), agentcfg.PromptSegmentFile{
		Segments: map[string]agentcfg.PromptSegment{"fixture-segment": {
			Instructions: "Segment instructions.", PromptTemplate: "Segment template:\n{{prompt}}",
		}},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestQueueAgentModelWithoutModelFlagWarnsAndLaunches(t *testing.T) {
	dir := t.TempDir()
	if err := harness.SaveFile(filepath.Join(dir, "harnesses.json"), harness.FileConfig{
		Harnesses: map[string]harness.HarnessConfig{"no-flag": {Command: []string{"no-flag", "--model", "fable"}}},
	}); err != nil {
		t.Fatal(err)
	}
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(store, Options{ConfigDir: dir, DataDir: t.TempDir(), Host: newDispatchCaptureHost()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	fields := map[string]any{}
	a.dispatchModelFields(fields, data.DispatchTargetSpec{Harness: "no-flag", Model: "profile-model"}, "no-flag")
	if _, ok := fields[dispatchPaneModelField]; ok {
		t.Fatalf("model field set despite missing modelFlag: %v", fields)
	}
	if len(a.Warnings) == 0 || !strings.Contains(a.Warnings[len(a.Warnings)-1], `launching without model "profile-model"`) {
		t.Fatalf("missing warning: %v", a.Warnings)
	}
}
