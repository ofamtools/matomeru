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

// Delivery is how one harness takes a submitted prompt, derived from its
// harnesses.json entry.
type Delivery struct {
	// Delay is the pause between the paste and Enter.
	Delay time.Duration
	// Shell sends text+"\r" in one write with no paste frame (a shell runs
	// each pasted line, and needs no pause).
	Shell bool
	// Check, when set, is asked before Enter is written; a non-nil error
	// aborts the delivery without pressing Enter (a cancelled context).
	Check func() error
}

// DeliveryFor returns the Delivery for entry: its submitDelayMs when positive
// (else DefaultSubmitDelay) and its Shell flag.
func DeliveryFor(entry Entry) Delivery {
	d := Delivery{Delay: DefaultSubmitDelay, Shell: entry.Shell}
	if entry.SubmitDelayMs > 0 {
		d.Delay = time.Duration(entry.SubmitDelayMs) * time.Millisecond
	}
	return d
}

// DeliveryForID resolves harnessID against cfg and returns its Delivery, or
// the default (paste, default delay) when the harness is unknown.
func DeliveryForID(harnessID string, cfg FileConfig) Delivery {
	if entry, ok := ResolveEntry(harnessID, cfg); ok {
		return DeliveryFor(entry)
	}
	return Delivery{Delay: DefaultSubmitDelay}
}

// PromptWrites returns the first write and, when the prompt needs one, the
// Enter that follows it after d.Delay (nil when the first write already
// submits). Empty text is a bare Enter; a shell gets text+"\r"; any other
// harness gets the bracketed paste, then Enter alone.
func (d Delivery) PromptWrites(text string) (first, enter []byte) {
	switch {
	case text == "":
		return []byte(submitKey), nil
	case d.Shell:
		return []byte(text + submitKey), nil
	}
	return PasteFrame(text), []byte(submitKey)
}

// DeliverPrompt is the one way a prompt reaches a running harness: write the
// first frame (see PromptWrites), wait d.Delay so the TUI has finished reading
// the paste, then write Enter as its own chunk unless d.Check refuses. sleep
// is time.Sleep in production.
func DeliverPrompt(write func([]byte) error, sleep func(time.Duration), text string, d Delivery) error {
	first, enter := d.PromptWrites(text)
	if err := write(first); err != nil {
		return err
	}
	if enter == nil {
		return nil
	}
	if sleep != nil {
		sleep(d.Delay)
	}
	if d.Check != nil {
		if err := d.Check(); err != nil {
			return err
		}
	}
	return write(enter)
}
