package configsources

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"ofam.dev/matomeru/harness"
	"ofam.dev/matomeru/internal/config"
)

func collection(t *testing.T, dir, name string) Collection {
	t.Helper()
	c, ok := CollectionNamed(dir, name, func() time.Time { return time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC) })
	if !ok {
		t.Fatalf("no collection %q", name)
	}
	return c
}

func readFileJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The agent profile records are the merged catalog's profiles, with role
// and harness served as references and provenance on every record.
func TestAgentProfileRecordsAreTheMergedCatalog(t *testing.T) {
	dir := t.TempDir()
	c := collection(t, dir, AgentProfileSourceName)
	recs, err := c.Records(AgentProfileSourceName)
	if err != nil {
		t.Fatal(err)
	}
	cat := config.DefaultAgentProfileCatalog()
	if len(recs) != len(cat.Profiles) {
		t.Fatalf("%d records, want %d", len(recs), len(cat.Profiles))
	}
	for _, r := range recs {
		p := cat.Profiles[r.ID]
		if ref, _ := r.Fields["model"].(map[string]any); (p.Model != "" && (ref["kind"] != ModelKind || ref["id"] != p.Model)) || r.Fields[FieldSource] != "builtin" || r.Fields[FieldBuiltIn] != true {
			t.Errorf("%s: fields %v do not match %+v", r.ID, r.Fields, p)
		}
		if ref, _ := r.Fields["harness"].(map[string]any); ref["kind"] != HarnessSourceName || ref["id"] != p.Harness {
			t.Errorf("%s: harness = %v, want a harness ref to %q", r.ID, r.Fields["harness"], p.Harness)
		}
		if ref, _ := r.Fields["role"].(map[string]any); ref["kind"] != AgentRoleSourceName || ref["id"] != p.Role {
			t.Errorf("%s: role = %v", r.ID, r.Fields["role"])
		}
		if r.Fields[FieldDefault] != (r.ID == cat.Default) {
			t.Errorf("%s: default = %v", r.ID, r.Fields[FieldDefault])
		}
	}
}

// The profile writer keeps only what differs from the built-in: one field
// under its id (a ref written as its id), archive as disabled, the file's
// default, and a value set back to the built-in's removes the entry. The
// merged catalog every dispatcher reads sees each write.
func TestAgentProfileWriterOverlaysChangedFields(t *testing.T) {
	dir := t.TempDir()
	c := collection(t, dir, AgentProfileSourceName)
	builtin := config.DefaultAgentProfiles()["opus-implementer"]
	if err := c.Write(AgentProfileSourceName, "opus-implementer", map[string]any{
		"reasoningLevel": "low", "model": builtin.Model, "harness": map[string]any{"kind": "harness", "id": "claude"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	entry := readFileJSON(t, c.Path)["profiles"].(map[string]any)["opus-implementer"].(map[string]any)
	if len(entry) != 2 || entry["reasoningLevel"] != "low" || entry["harness"] != "claude" {
		t.Fatalf("entry = %v, want only reasoningLevel low and harness claude", entry)
	}
	if err := c.Write(AgentProfileSourceName, "opus-implementer", map[string]any{c.ArchiveField(""): true, FieldDefault: true}, nil); err != nil {
		t.Fatal(err)
	}
	cat, err := config.LoadAgentProfiles(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	if p := cat.Profiles["opus-implementer"]; p.ReasoningLevel != "low" || !p.Disabled || cat.Default != "opus-implementer" {
		t.Fatalf("catalog after write: %+v default %q", p, cat.Default)
	}
	if err := c.Write(AgentProfileSourceName, "opus-implementer", map[string]any{"reasoningLevel": builtin.ReasoningLevel, c.ArchiveField(""): false, FieldDefault: false}, []string{"harness"}); err != nil {
		t.Fatal(err)
	}
	if file := readFileJSON(t, c.Path); len(file["profiles"].(map[string]any)) != 0 || file[FieldDefault] != nil {
		t.Fatalf("file after setting the built-in values back = %v, want no entry and no default", file)
	}
	if err := c.Write(AgentProfileSourceName, "opus-implementer", map[string]any{"builtIn": false}, nil); err == nil {
		t.Fatal("writing a derived field succeeded")
	}
}

// A role entry replaces the whole nudge, so writing one field keeps the
// built-in's other fields; roleNudges is folded into roles on write.
func TestAgentRoleWriterWritesWholeNudge(t *testing.T) {
	dir := t.TempDir()
	c := collection(t, dir, AgentRoleSourceName)
	if err := os.WriteFile(c.Path, []byte(`{"roleNudges": {"qa": {"enabled": true, "start": 2, "every": 3, "message": "old"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	base := config.DefaultRoleNudges()[config.RoleArchitectReviewer]
	if err := c.Write(AgentRoleSourceName, config.RoleArchitectReviewer, map[string]any{"message": "look again"}, nil); err != nil {
		t.Fatal(err)
	}
	file := readFileJSON(t, c.Path)
	roles := file["roles"].(map[string]any)
	got := roles[config.RoleArchitectReviewer].(map[string]any)
	if got["message"] != "look again" || got["every"] != float64(base.Every) || got["enabled"] != base.Enabled {
		t.Fatalf("role entry = %v, want the built-in nudge with the new message", got)
	}
	if file["roleNudges"] != nil || roles["qa"] == nil {
		t.Fatalf("roleNudges not folded into roles: %v", file)
	}
}

// Prompt segments write prompt_segments.json the same way (profileId ref).
func TestPromptSegmentWriter(t *testing.T) {
	dir := t.TempDir()
	c := collection(t, dir, PromptSegmentSourceName)
	if err := c.Write(PromptSegmentSourceName, "mine", map[string]any{"name": "Mine", "profileId": map[string]any{"kind": AgentProfileSourceName, "id": "sol-worker"}}, nil); err != nil {
		t.Fatal(err)
	}
	cat, err := config.LoadPromptSegments(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	if s := cat.Segments["mine"]; s.Name != "Mine" || s.ProfileID != "sol-worker" {
		t.Fatalf("segment = %+v", s)
	}
}

func TestBuiltInProfileHarnessesResolve(t *testing.T) {
	for _, p := range config.DefaultAgentProfileCatalog().List(true) {
		if _, ok := harness.ResolveEntry(p.Harness, harness.FileConfig{}); !ok {
			t.Errorf("built-in profile %q: harness %q is not a built-in harness", p.ID, p.Harness)
		}
	}
}
