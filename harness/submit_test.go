package harness

import (
	"testing"
	"time"
)

// A prompt is two writes with a pause between: the paste, then Enter alone.
// Enter in the paste's own chunk is read as part of the paste and never submits.
func TestDeliverPromptSplitsPasteAndEnter(t *testing.T) {
	var events []string
	write := func(b []byte) error { events = append(events, "w:"+string(b)); return nil }
	sleep := func(d time.Duration) { events = append(events, "sleep:"+d.String()) }
	long := "line one\nline two\x1b[201~ evil\n" + string(make([]byte, 0))
	if err := DeliverPrompt(write, sleep, long, 250*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	want := []string{"w:\x1b[200~line one\nline two evil\n\x1b[201~", "sleep:250ms", "w:\r"}
	if len(events) != 3 || events[0] != want[0] || events[1] != want[1] || events[2] != want[2] {
		t.Fatalf("events = %q, want %q", events, want)
	}
}

func TestSubmitDelayFromHarnessConfig(t *testing.T) {
	cfg := FileConfig{Harnesses: map[string]HarnessConfig{"claude": {SubmitDelayMs: 400}}}
	if got := SubmitDelayFor("claude", cfg); got != 400*time.Millisecond {
		t.Fatalf("claude = %v, want 400ms", got)
	}
	if got := SubmitDelayFor("codex", cfg); got != DefaultSubmitDelay {
		t.Fatalf("codex = %v, want default", got)
	}
}
