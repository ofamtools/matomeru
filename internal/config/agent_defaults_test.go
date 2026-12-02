package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The embedded defaults must merge to exactly the catalogs the Go literals
// used to build (captured in testdata/agent_catalog_golden.json).
func TestEmbeddedDefaultsMatchGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/agent_catalog_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Profiles        AgentProfileCatalog
		Segments        PromptSegmentCatalog
		ReasoningLevels []string
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	if got := MergeAgentProfiles(AgentProfileFile{}); !reflect.DeepEqual(got, golden.Profiles) {
		t.Errorf("profile catalog differs from golden:\n got %+v\nwant %+v", got, golden.Profiles)
	}
	if got := MergePromptSegments(PromptSegmentFile{}); !reflect.DeepEqual(got, golden.Segments) {
		t.Errorf("segment catalog differs from golden")
	}
	if !reflect.DeepEqual(ReasoningLevels, golden.ReasoningLevels) {
		t.Errorf("reasoning levels = %v", ReasoningLevels)
	}
}

// roleNudges (old) and roles (new) both load; roles wins per role; saving
// writes roles.
func TestRolesAliasLoadsAndSaves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, AgentProfilesFileName)
	for _, key := range []string{"roleNudges", "roles"} {
		body := `{"` + key + `":{"qa":{"enabled":true,"start":3,"every":2,"message":"hi"}}}`
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		cat, err := LoadAgentProfiles(path)
		if err != nil {
			t.Fatal(err)
		}
		if n := cat.RoleNudges["qa"]; n.Message != "hi" || n.Start != 3 {
			t.Errorf("%s: nudge = %+v", key, n)
		}
		if _, ok := cat.RoleNudges[RoleArchitectReviewer]; !ok {
			t.Errorf("%s: built-in nudge lost", key)
		}
	}
	file, _ := LoadAgentProfileFile(path)
	if err := SaveAgentProfileFile(path, file); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	var out map[string]json.RawMessage
	_ = json.Unmarshal(raw, &out)
	if _, ok := out["roles"]; !ok {
		t.Errorf("saved file lacks roles: %s", raw)
	}
	if _, ok := out["roleNudges"]; ok {
		t.Errorf("saved file still has roleNudges: %s", raw)
	}
}

// One file holding both keys: roles wins per role, other roleNudges survive.
func TestRolesAndRoleNudgesInOneFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), AgentProfilesFileName)
	body := `{"roleNudges":{"qa":{"enabled":true,"start":1,"every":1,"message":"old"},"verifier":{"enabled":true,"start":2,"every":2,"message":"keep"}},"roles":{"qa":{"enabled":true,"start":5,"every":5,"message":"new"}}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := LoadAgentProfiles(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := cat.RoleNudges["qa"]; n.Message != "new" || n.Start != 5 {
		t.Errorf("qa = %+v, want roles to win", n)
	}
	if n := cat.RoleNudges["verifier"]; n.Message != "keep" {
		t.Errorf("verifier = %+v, want roleNudges entry kept", n)
	}
}
