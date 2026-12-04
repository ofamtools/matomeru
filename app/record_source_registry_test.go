package app

import (
	"os"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/ext"
	agentcfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

// Agent profiles are a served noun: the app lists the built-ins, an edit of
// a profile through the store (as the edit form commits it) writes only that
// field to agent_profiles.json, which the dispatch catalog reads next; undo
// takes it back out and archive sets disabled.
func TestAgentProfileEditsWriteTheFile(t *testing.T) {
	a, dir := definitionApp(t)
	const kind = "agent.profile"
	name, src := a.recordSourceFor(kind)
	if name != kind {
		t.Fatalf("agent.profile is served by %q", name)
	}
	recs, err := src.Records(t.Context(), kind)
	if err != nil || len(recs) != len(agentcfg.DefaultAgentProfiles()) {
		t.Fatalf("records = %d, %v; want the %d built-ins", len(recs), err, len(agentcfg.DefaultAgentProfiles()))
	}
	ref := core.Ref{Kind: kind, ID: "opus-implementer"}
	for _, rec := range recs {
		if rec.ID == ref.ID {
			if _, err := ext.Shadow(a.Store, rec, User); err != nil { // the shadow a write would make
				t.Fatal(err)
			}
		}
	}
	if _, _, err := a.Store.Patch(data.PatchInput{Ref: ref, Fields: map[string]any{"reasoningLevel": "low"}}, User); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(agentcfg.AgentProfilesPath(dir))
	if p, _ := a.AgentCatalogs().Profiles.Get(ref.ID); p.ReasoningLevel != "low" || strings.Count(string(raw), ":") != 3 { // profiles, the id, the one field
		t.Fatalf("after edit: catalog %q, file %s", p.ReasoningLevel, raw)
	}
	if _, err := a.Store.UndoLast(User); err != nil {
		t.Fatal(err)
	}
	if p, _ := a.AgentCatalogs().Profiles.Get(ref.ID); p.ReasoningLevel != agentcfg.DefaultAgentProfiles()[ref.ID].ReasoningLevel {
		t.Fatalf("after undo reasoningLevel = %q", p.ReasoningLevel)
	}
	if _, _, err := a.Store.Archive(ref, User); err != nil {
		t.Fatal(err)
	}
	if p, _ := a.AgentCatalogs().Profiles.Get(ref.ID); !p.Disabled {
		t.Fatal("archive did not disable the profile")
	}
}
