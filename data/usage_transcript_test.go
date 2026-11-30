package data

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTranscriptUsageReadsClaudeAndCodexLogs(t *testing.T) {
	tests := []struct {
		file string
		want UsageSnapshot
	}{
		// Two prompts would be wrong: the tool result is a user record too.
		// The subagent's sidechain record counts for nothing.
		{"usage_claude.jsonl", UsageSnapshot{Model: "claude-opus-4-5", PromptCount: 1, TurnCount: 2, ContextTokens: 40520}},
		{"usage_codex.jsonl", UsageSnapshot{Model: "gpt-6.2-sol", PromptCount: 1, TurnCount: 2, ContextTokens: 39279, ContextLimit: 475000}},
	}
	for _, tc := range tests {
		var tu TranscriptUsage
		got, ok := tu.Scan(filepath.Join("testdata", tc.file))
		if !ok || got != tc.want {
			t.Errorf("%s: usage = %+v (ok %v), want %+v", tc.file, got, ok, tc.want)
		}
	}
}

// A second scan reads only what was appended, and leaves a line still being
// written for the next one.
func TestTranscriptUsageScansIncrementally(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	write := func(s string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	prompt := `{"type":"user","message":{"content":"go"}}` + "\n"
	write(prompt)
	var tu TranscriptUsage
	if got, _ := tu.Scan(path); got.PromptCount != 1 {
		t.Fatalf("first scan: %+v", got)
	}
	write(prompt + `{"type":"user","message":{"content":"half`)
	if got, _ := tu.Scan(path); got.PromptCount != 2 {
		t.Fatalf("second scan counted %d prompts, want 2 (one old, one appended, the unfinished line left)", got.PromptCount)
	}
	write(` a line"}}` + "\n")
	if got, _ := tu.Scan(path); got.PromptCount != 3 {
		t.Fatalf("third scan counted %d prompts, want 3", got.PromptCount)
	}
	if _, ok := tu.Scan(filepath.Join(t.TempDir(), "missing.jsonl")); ok {
		t.Fatal("a missing transcript read as ok")
	}
}
