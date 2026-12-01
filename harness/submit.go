package harness

import (
	"strings"
	"time"
)

// DefaultSubmitDelay is how long DeliverPrompt waits between the end of a
// bracketed paste and the Enter that submits it. An Enter written in the same
// chunk as the paste end is read by the harness TUI as part of the paste (a
// newline in the input box), so the prompt is typed but never submitted.
const DefaultSubmitDelay = 150 * time.Millisecond

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
	submitKey  = "\r"
)

// PasteFrame wraps text in a bracketed paste with no trailing Enter, stripping
// any embedded paste-end marker so the text cannot close the paste early.
func PasteFrame(text string) []byte {
	return []byte(pasteStart + strings.ReplaceAll(text, pasteEnd, "") + pasteEnd)
}

// SubmitDelay returns the pause between paste and Enter for entry: its
// submitDelayMs setting in harnesses.json when positive, else
// DefaultSubmitDelay.
func SubmitDelay(entry Entry) time.Duration {
	if entry.SubmitDelayMs > 0 {
		return time.Duration(entry.SubmitDelayMs) * time.Millisecond
	}
	return DefaultSubmitDelay
}

// SubmitDelayFor resolves harnessID against cfg and returns its SubmitDelay,
// or DefaultSubmitDelay when the harness is unknown.
func SubmitDelayFor(harnessID string, cfg FileConfig) time.Duration {
	if entry, ok := ResolveEntry(harnessID, cfg); ok {
		return SubmitDelay(entry)
	}
	return DefaultSubmitDelay
}

// DeliverPrompt is the one way a prompt reaches a running harness: write the
// bracketed paste, wait delay (so the TUI has finished reading the paste),
// then write Enter as its own chunk. sleep is time.Sleep in production.
func DeliverPrompt(write func([]byte) error, sleep func(time.Duration), text string, delay time.Duration) error {
	if err := write(PasteFrame(text)); err != nil {
		return err
	}
	if sleep != nil {
		sleep(delay)
	}
	return write([]byte(submitKey))
}
