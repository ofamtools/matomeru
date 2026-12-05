package app

import (
	"testing"

	"ofam.dev/matomeru/data"

	agentcfg "ofam.dev/matomeru/internal/config"
)

func TestWorkSettingDefaults(t *testing.T) {
	want := map[string]any{
		SetUnifiedWorkNav: true, SetWorkDefaultGrouping: WorkGroupingDomainFeature,
		SetWorkShowExtrasInline: true, SetWorkQueueInherited: true, SetWorkUnreviewedDoneDot: true,
		SetWorkHideFinalStatuses: false, SetWorkMarkGutter: true, SetWorkMarkBadge: true, SetWorkMarkGutterDedupe: true,
		SetWorkNeedsMeStrip: true, SetWorkTaskIdeas: true, SetWorkIdeasShowPromoted: false,
		SetRefinerAutoAccept: false, SetRefinerAgentProfile: "refiner-default",
		SetRefinerPromptSegment: "refiner", SetRefinerFoldOriginals: true,
		agentcfg.RefinerPreviewPromptKey: agentcfg.DefaultRefinerPreviewPrompt,
		SetWorkNavLanes:                  true, SetWorkTaskLaneStrip: true, SetWorkShowExtraViews: true, SetWorkDefaultCaptureReadiness: data.ReadinessRaw,
		SetWorkGutterColumns:    "attention,refinement,pipeline,flags,subtasks",
		SetLineagePlaceAtSource: true, SetLineageJoinPlacement: data.JoinPlacementFirst, SetLineageRelateAuthor: true,
	}
	defaults := DefaultSettings()
	for _, sp := range SettingSpecs() {
		if def, ok := want[sp.Name]; ok {
			if sp.Default != def || defaults[sp.Name] != def || sp.Description == "" {
				t.Errorf("%s: default %v (in DefaultSettings %v), want %v", sp.Name, sp.Default, defaults[sp.Name], def)
			}
			delete(want, sp.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("work settings missing: %v", want)
	}
	var a *App
	if !a.unifiedWorkNavEnabled() || a.refinerAutoAccept() || a.workDefaultGrouping() != WorkGroupingDomainFeature || a.refinerAgentProfile() != "refiner-default" {
		t.Error("accessors without loaded settings do not return the declared defaults")
	}
}

func TestRefinerSettingDefaultsMatchConfig(t *testing.T) {
	d := agentcfg.DefaultRefinerSettings()
	want := map[string]any{
		SetRefinerAgentProfile: d.AgentProfile, SetRefinerPromptSegment: d.PromptSegment,
		SetRefinerAutoAccept: d.AutoAccept, SetRefinerFoldOriginals: d.FoldOriginals,
		agentcfg.RefinerPreviewPromptKey: agentcfg.DefaultRefinerPreviewPrompt,
	}
	for _, sp := range SettingSpecs() {
		if def, ok := want[sp.Name]; ok {
			if sp.Default != def {
				t.Errorf("%s: default %v, config says %v", sp.Name, sp.Default, def)
			}
			delete(want, sp.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("refiner keys not declared: %v", want)
	}
}
