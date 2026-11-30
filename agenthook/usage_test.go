package agenthook_test

import (
	"os"
	"path/filepath"
	"testing"

	"ofam.dev/matomeru/agenthook"
)

// Each adapter reads its harness's usage shape from the raw payload into the
// typed snapshot, and the forwarded payload still carries no usage blob.
func TestTranslateExtractsUsagePerHarness(t *testing.T) {
	tests := []struct {
		harness string
		want    agenthook.UsageSnapshot
	}{
		{"claude", agenthook.UsageSnapshot{Model: "claude-opus-4-5", ContextTokens: 87000, ContextLimit: 200000, ContextPctUsed: 43.5, ContextPctLeft: 56.5}},
		{"codex", agenthook.UsageSnapshot{Model: "gpt-6.2-sol", ContextTokens: 39279, ContextLimit: 475000}},
		{"gemini", agenthook.UsageSnapshot{Model: "gemini-3-pro", ContextTokens: 91000}},
		{"antigravity", agenthook.UsageSnapshot{Model: "neon-3-ultra", TurnCount: 62, ContextTokens: 410000, ContextLimit: 1000000}},
		{"omp", agenthook.UsageSnapshot{Model: "gpt-6.1-sol", ContextTokens: 120000, ContextLimit: 400000, ContextPctUsed: 30}},
		{"generic", agenthook.UsageSnapshot{Model: "local-llm", PromptCount: 4, TurnCount: 9, ContextTokens: 5000, ContextLimit: 32000}},
	}
	for _, tc := range tests {
		t.Run(tc.harness, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "usage", tc.harness+".json"))
			if err != nil {
				t.Fatal(err)
			}
			res := agenthook.Translate(tc.harness, "", raw)
			if res.SkipReason != "" {
				t.Fatalf("skipped: %s", res.SkipReason)
			}
			if res.Event.Usage == nil || *res.Event.Usage != tc.want {
				t.Fatalf("usage = %+v, want %+v", res.Event.Usage, tc.want)
			}
			for _, key := range []string{"usage", "context_window", "cost"} {
				if _, ok := res.Event.Payload[key]; ok {
					t.Errorf("forwarded payload kept %q", key)
				}
			}
		})
	}
}

func TestTranslateWithoutUsageSendsNoSnapshot(t *testing.T) {
	res := agenthook.Translate("claude", "", []byte(`{"hook_event_name":"Stop","session_id":"s1"}`))
	if res.SkipReason != "" || res.Event.Usage != nil {
		t.Fatalf("skip %q usage %+v, want an event with no usage", res.SkipReason, res.Event.Usage)
	}
}
