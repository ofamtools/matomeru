package main

import (
	"strings"
	"testing"

	agentcfg "ofam.dev/matomeru/internal/config"
)

// The agent config nouns' CLI writers change the user's file, and
// `mtm agent profiles` sees each change: duplicate, set-default and disable
// (left out of the list, shown with --all).
func TestAgentProfileCLIWriters(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("MTM_CONFIG_DIR", cfg)
	for _, args := range [][]string{
		{"agent.profile", "duplicate", "opus-implementer", "my-opus"},
		{"agent.profile", "set-default", "my-opus"},
		{"agent.profile", "edit", "my-opus", "reasoningLevel", "low"},
		{"agent.profile", "disable", "sol-worker"},
		{"agent.role", "edit", "qa", "message", "test it"},
		{"prompt.segment", "set-default", "review"},
	} {
		if _, stderr, code := runCLI(t, args...); code != 0 {
			t.Fatalf("mtm %s: %s", strings.Join(args, " "), stderr)
		}
	}
	cats, err := agentcfg.LoadAgentCatalogs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := cats.Profiles.Get("my-opus"); cats.Profiles.Default != "my-opus" || p.ReasoningLevel != "low" || p.Model == "" {
		t.Fatalf("my-opus = %+v, default %q", p, cats.Profiles.Default)
	}
	if cats.Profiles.RoleNudges["qa"].Message != "test it" || cats.Segments.Default != "review" {
		t.Fatalf("role qa %+v, segment default %q", cats.Profiles.RoleNudges["qa"], cats.Segments.Default)
	}
	list, _, _ := runCLI(t, "agent", "profiles")
	all, _, _ := runCLI(t, "agent", "profiles", "--all")
	if strings.Contains(list, "sol-worker") || !strings.Contains(all, "sol-worker") {
		t.Fatalf("disabled profile: list\n%s\n--all\n%s", list, all)
	}
}
