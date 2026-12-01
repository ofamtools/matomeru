package harness

import (
	"errors"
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
	if err := DeliverPrompt(write, sleep, long, Delivery{Delay: 250 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	want := []string{"w:\x1b[200~line one\nline two evil\n\x1b[201~", "sleep:250ms", "w:\r"}
	if len(events) != 3 || events[0] != want[0] || events[1] != want[1] || events[2] != want[2] {
		t.Fatalf("events = %q, want %q", events, want)
	}
}

func TestDeliveryFromHarnessConfig(t *testing.T) {
	cfg := FileConfig{Harnesses: map[string]HarnessConfig{"claude": {SubmitDelayMs: 400}}}
	if got := DeliveryForID("claude", cfg); got.Delay != 400*time.Millisecond || got.Shell {
		t.Fatalf("claude = %+v, want 400ms paste", got)
	}
	if got := DeliveryForID("codex", cfg); got.Delay != DefaultSubmitDelay {
		t.Fatalf("codex = %+v, want default", got)
	}
	if got := DeliveryForID("zsh", cfg); !got.Shell {
		t.Fatalf("zsh = %+v, want shell", got)
	}
}

func TestDeliverPromptBareEnterShellAndCheck(t *testing.T) {
	run := func(text string, d Delivery) (writes []string, slept int, err error) {
		err = DeliverPrompt(func(b []byte) error { writes = append(writes, string(b)); return nil },
			func(time.Duration) { slept++ }, text, d)
		return
	}
	if w, n, _ := run("", Delivery{Delay: time.Second}); len(w) != 1 || w[0] != "\r" || n != 0 {
		t.Fatalf("bare Enter: writes %q slept %d", w, n)
	}
	if w, n, _ := run("ls\n", Delivery{Delay: time.Second, Shell: true}); len(w) != 1 || w[0] != "ls\n\r" || n != 0 {
		t.Fatalf("shell: writes %q slept %d", w, n)
	}
	stop := errors.New("cancelled")
	w, _, err := run("hi", Delivery{Delay: time.Millisecond, Check: func() error { return stop }})
	if err != stop || len(w) != 1 || w[0] != "\x1b[200~hi\x1b[201~" {
		t.Fatalf("cancelled: writes %q err %v (Enter must not be sent)", w, err)
	}
}
