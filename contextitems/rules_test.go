package contextitems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/contextitems"
)

// TestRuleExamples runs every bundled rule's example through the whole
// default rule set: each wanted value is found with the rule's kind.
func TestRuleExamples(t *testing.T) {
	kinds := map[string]bool{}
	for _, r := range contextitems.DefaultRuleFile().Rules {
		kinds[r.Kind] = true
		if r.Example == nil || len(r.Example.Want) == 0 {
			t.Errorf("rule %s has no example", r.ID)
			continue
		}
		items := contextitems.Extract(r.Example.Text, contextitems.Options{})
		for _, want := range r.Example.Want {
			if !slices.ContainsFunc(items, func(it contextitems.Item) bool {
				return it.Kind == r.Kind && strings.TrimSpace(it.Value) == want
			}) {
				t.Errorf("rule %s: example %q: want %s %q, got %+v", r.ID, r.Example.Text, r.Kind, want, items)
			}
		}
	}
	// The kinds the owner asked for (2026-12-04) each have a rule.
	for _, k := range []string{"ref", "issue", "commit", "branch", "repo", "error", "image", "command", "dir"} {
		if !kinds[k] {
			t.Errorf("no rule produces kind %q", k)
		}
	}
}

// TestUserRuleFile: a user's file adds a made-up kind with its rule, puts it
// before a bundled rule, replaces a bundled rule by id, and a rule that does
// not compile is named while the rest still run.
func TestUserRuleFile(t *testing.T) {
	user := `{"rules": [
		{"id": "ticket.key", "kind": "ticket", "matcher": "regex", "pattern": "\\bTKT-[0-9]+\\b", "before": "file.path",
		 "example": {"text": "see TKT-42", "want": ["TKT-42"]}},
		{"id": "commit.git", "kind": "commit", "matcher": "regex", "pattern": "\\bsha ([0-9a-f]{7,40})\\b", "group": 1},
		{"id": "broken", "kind": "x", "matcher": "magic", "pattern": "x"}
	]}`
	f, err := contextitems.LayerJSON(contextitems.DefaultRuleFile(), []byte(user))
	if err != nil {
		t.Fatal(err)
	}
	rs, err := contextitems.Compile(f)
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("compile error = %v, want one naming rule broken", err)
	}
	if !slices.Contains(rs.Kinds(), "ticket") {
		t.Fatalf("kinds %v lack ticket", rs.Kinds())
	}
	ids := []string{}
	for _, r := range rs.Rules() {
		ids = append(ids, r.ID)
	}
	if slices.Index(ids, "ticket.key") != slices.Index(ids, "file.path")-1 {
		t.Errorf("ticket.key is not right before file.path: %v", ids)
	}
	items := contextitems.Extract("see TKT-42 and sha 1a2b3c4d, not commit 9f9f9f9", contextitems.Options{Rules: rs})
	got := map[string]string{}
	for _, it := range items {
		got[it.Value] = it.Kind
	}
	if got["TKT-42"] != "ticket" || got["1a2b3c4d"] != "commit" || got["9f9f9f9"] != "" {
		t.Errorf("items = %v", got)
	}
}
