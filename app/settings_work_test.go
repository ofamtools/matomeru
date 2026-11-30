package app

import "testing"

func TestWorkSettingDefaults(t *testing.T) {
	want := map[string]any{
		SetUnifiedWorkNav: true, SetWorkDefaultGrouping: WorkGroupingDomainFeature,
		SetWorkShowExtrasInline: true, SetWorkQueueInherited: true, SetWorkUnreviewedDoneDot: true,
		SetWorkHideFinalStatuses: false, SetWorkMarkGutter: true,
		SetRefinerAutoAccept: false, SetRefinerAgentProfile: "refiner-default",
		SetRefinerPromptSegment: "refiner", SetRefinerFoldOriginals: true,
	}
	specs := workSettingSpecs()
	if len(specs) != len(want) {
		t.Fatalf("%d work settings, want %d", len(specs), len(want))
	}
	defaults := DefaultSettings()
	for _, sp := range specs {
		if def, ok := want[sp.Name]; !ok || sp.Default != def || defaults[sp.Name] != def || sp.Description == "" {
			t.Errorf("%s: default %v (in DefaultSettings %v), want %v", sp.Name, sp.Default, defaults[sp.Name], def)
		}
	}
	var a *App
	if !a.unifiedWorkNavEnabled() || a.refinerAutoAccept() || a.workDefaultGrouping() != WorkGroupingDomainFeature || a.refinerAgentProfile() != "refiner-default" {
		t.Error("accessors without loaded settings do not return the declared defaults")
	}
}
