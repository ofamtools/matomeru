package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
)

// Hooks that send no tokens leave the context to the session transcript,
// read at most once per debounce window; a hook that does send usage wins.
func TestTelemetryUsageFromHooksAndDebouncedTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	turn := func(id string, tokens string) string {
		return `{"type":"assistant","message":{"id":"` + id + `","model":"claude-opus-4-5","content":[],"usage":{"input_tokens":` + tokens + `}}}` + "\n"
	}
	appendLog := func(s string) {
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
	appendLog(`{"type":"user","message":{"content":"go"}}` + "\n" + turn("m1", "1000"))

	ts := newTelemetryStore()
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	event := func(ev HookEvent) data.UsageSnapshot {
		t.Helper()
		ev.PaneID, ev.Harness = "p1", "claude"
		ev.Payload = map[string]any{"transcript_path": path}
		ts.recordEvent(ev, now)
		tel, _ := ts.snapshot("p1")
		if tel["p1"].Usage == nil {
			t.Fatal("no usage on the pane")
		}
		return *tel["p1"].Usage
	}

	got := event(HookEvent{Kind: HookKindState, State: StateRunning, Prompt: "go"})
	want := data.UsageSnapshot{Model: "claude-opus-4-5", Harness: "claude", PromptCount: 1, TurnCount: 1, ContextTokens: 1000}
	if got != want {
		t.Fatalf("first event: %+v, want %+v", got, want)
	}

	// Inside the debounce window the grown transcript is not read again.
	appendLog(turn("m2", "2000"))
	now = now.Add(transcriptUsageDebounce - time.Second)
	if got = event(HookEvent{Kind: HookKindActivity, State: StateRunning, Tool: "Read"}); got.ContextTokens != 1000 {
		t.Fatalf("transcript re-read inside the debounce window: %+v", got)
	}
	now = now.Add(2 * time.Second)
	if got = event(HookEvent{Kind: HookKindActivity, State: StateRunning, Tool: "Read"}); got.ContextTokens != 2000 || got.TurnCount != 2 {
		t.Fatalf("after the debounce window: %+v, want 2000 tokens over 2 turns", got)
	}

	// A hook that reports usage is the newer figure, and ends the fallback.
	got = event(HookEvent{Kind: HookKindState, State: StateDone,
		Usage: &data.UsageSnapshot{Model: "claude-opus-4-5[1m]", ContextTokens: 5000, ContextLimit: 1000000}})
	want = data.UsageSnapshot{Model: "claude-opus-4-5[1m]", Harness: "claude", PromptCount: 1, TurnCount: 2, ContextTokens: 5000, ContextLimit: 1000000}
	if got != want {
		t.Fatalf("hook usage: %+v, want %+v", got, want)
	}

	ts.clearPane("p1")
	if len(ts.usage) != 0 {
		t.Fatal("a closed pane kept its usage state")
	}
}
