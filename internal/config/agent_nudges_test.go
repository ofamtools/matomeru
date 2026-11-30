package config

import "testing"

func TestInvocationNudgeRoleAndSchedule(t *testing.T) {
	cat := DefaultAgentProfileCatalog()
	for _, tc := range []struct {
		profile, harness string
		step             int
		want             bool
	}{
		{"neon-architect", "antigravity", 49, false},
		{"neon-architect", "antigravity", 50, true},
		{"neon-architect", "antigravity", 51, false},
		{"neon-architect", "antigravity", 75, true},
		{"neon-architect", "antigravity", 100, true},
		{"opus-orchestrator", "claude-opus", 50, false},
		{"reviewer-neon", "antigravity", 50, false},
		{"missing", "antigravity", 50, false},
		{"", "antigravity", 50, true},
		{"", "codex", 50, false},
	} {
		if got := cat.InvocationNudge(tc.profile, tc.harness, tc.step); (got != "") != tc.want {
			t.Errorf("profile=%q harness=%q step=%d: %q, want nudge=%v", tc.profile, tc.harness, tc.step, got, tc.want)
		}
	}
}

func TestInvocationNudgeConfigRoundTrip(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		path := AgentProfilesPath(t.TempDir())
		file := AgentProfileFile{
			RoleNudges: map[string]StepNudge{RoleArchitectReviewer: {Enabled: enabled, Start: 3, Every: 2, Message: "delegate"}},
			Profiles:   map[string]AgentProfile{"custom-architect": {Role: RoleArchitectReviewer, Harness: "antigravity"}},
		}
		if err := SaveAgentProfileFile(path, file); err != nil {
			t.Fatal(err)
		}
		cat, err := LoadAgentProfiles(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, step := range []int{2, 3, 4, 5, 50} {
			want := ""
			if enabled && (step == 3 || step == 5) {
				want = "delegate"
			}
			if got := cat.InvocationNudge("custom-architect", "antigravity", step); got != want {
				t.Errorf("enabled=%v step=%d: %q, want %q", enabled, step, got, want)
			}
		}
	}
}
