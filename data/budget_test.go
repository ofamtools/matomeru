package data

import "testing"

func TestEvaluatePaneBudget(t *testing.T) {
	cfg := ParseBudgetConfig(
		[]any{
			map[string]any{"match": "neon-3-ultra", "maxPrompts": 5},
			map[string]any{"match": "*neon*", "warnTurns": 50, "maxTurns": 100},
			map[string]any{"match": "*opus*[1m]*", "warnContextTokens": 500000, "maxContextTokens": 800000},
			map[string]any{"match": "codex", "warnContextPctLeft": 30, "maxContextPctLeft": 10},
			map[string]any{"match": "*-fable", "warnPrompts": 3},
			map[string]any{"match": "default", "warnContextPctUsed": 70, "maxContextPctUsed": 85},
		},
		[]any{
			map[string]any{"match": "*opus*", "limit": 200000},
			map[string]any{"match": "default", "limit": 100000},
		},
	)
	tests := []struct {
		name   string
		snap   UsageSnapshot
		state  string
		reason string
	}{
		{"nothing known", UsageSnapshot{}, BudgetOK, ""},
		{"exact model beats its glob", UsageSnapshot{Model: "neon-3-ultra", TurnCount: 500, PromptCount: 5}, BudgetOver, "prompts 5 ≥ 5"},
		{"glob: turns warn", UsageSnapshot{Model: "neon-3-flash", TurnCount: 50}, BudgetWarn, "turns 50 ≥ 50"},
		{"glob: turns over", UsageSnapshot{Model: "Neon-3-Flash", TurnCount: 100}, BudgetOver, "turns 100 ≥ 100"},
		{"glob beats harness", UsageSnapshot{Model: "neon-3-flash", Harness: "codex", ContextPctLeft: 5}, BudgetOK, ""},
		{"glob with a literal bracket: context tokens", UsageSnapshot{Model: "claude-opus-4-5[1m]", ContextTokens: 600000}, BudgetWarn, "context tokens 600000 ≥ 500000"},
		{"harness: context left falls to warn", UsageSnapshot{Harness: "codex", ContextPctLeft: 30}, BudgetWarn, "context left 30% ≤ 30%"},
		{"harness: context left falls to max", UsageSnapshot{Harness: "codex", ContextPctUsed: 92}, BudgetOver, "context left 8% ≤ 10%"},
		{"harness id glob: prompts", UsageSnapshot{HarnessID: "claude-fable", PromptCount: 3}, BudgetWarn, "prompts 3 ≥ 3"},
		{"default: used from tokens and the model's limit", UsageSnapshot{Model: "claude-opus-4-5", ContextTokens: 150000}, BudgetWarn, "context used 75% ≥ 70%"},
		{"default: reported limit wins over the table", UsageSnapshot{Model: "claude-opus-4-5", ContextTokens: 150000, ContextLimit: 1000000}, BudgetOK, ""},
		{"default: over", UsageSnapshot{Model: "local", ContextTokens: 90000}, BudgetOver, "context used 90% ≥ 85%"},
		{"default: under", UsageSnapshot{Model: "local", ContextTokens: 10000, TurnCount: 900}, BudgetOK, ""},
	}
	for _, tc := range tests {
		state, reason := EvaluatePaneBudget(tc.snap, cfg)
		if state != tc.state || reason != tc.reason {
			t.Errorf("%s: got (%q, %q), want (%q, %q)", tc.name, state, reason, tc.state, tc.reason)
		}
	}
}

func TestDefaultBudgetSettingsParse(t *testing.T) {
	cfg := ParseBudgetConfig(DefaultBudgetSettings())
	if len(cfg.Rules) == 0 || len(cfg.Limits) == 0 {
		t.Fatalf("defaults parsed to %d rules, %d limits", len(cfg.Rules), len(cfg.Limits))
	}
	if state, _ := EvaluatePaneBudget(UsageSnapshot{Model: "neon-3-ultra", TurnCount: 120}, cfg); state != BudgetOver {
		t.Fatalf("a Neon pane at step 120 is %q by default, want over", state)
	}
}
