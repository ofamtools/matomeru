package terminal

import (
	"strings"

	"ofam.dev/matomeru/internal/terminalkeys"
	"ofam.dev/matomeru/subsystems/values"
)

// EncodeKey encodes a key for the default xterm keyboard modes. A paste
// carries its exact text with the key name "paste".
func EncodeKey(ev values.KeyEvent) []byte {
	return encodeKey(ev, false, false)
}

func encodeKey(ev values.KeyEvent, appCursor, bracketedPaste bool) []byte {
	if ev.Key == "paste" {
		return terminalkeys.EncodePaste(ev.Text, bracketedPaste)
	}
	if ev.Text != "" && !strings.HasPrefix(ev.Key, "ctrl+") {
		if strings.HasPrefix(ev.Key, "alt+") {
			return append([]byte{0x1b}, ev.Text...)
		}
		return []byte(ev.Text)
	}
	data, _ := terminalkeys.Encode(ev.Key, appCursor)
	return data
}

func (e *engine) sendKey(paneID string, ev values.KeyEvent) error {
	var appCursor, bracketedPaste bool
	if ev.Key == "paste" || terminalkeys.IsCursorKey(ev.Key) {
		frame, err := e.Snapshot(paneID, 0)
		if err != nil {
			return err
		}
		appCursor, bracketedPaste = frame.inputModes()
	}
	data := encodeKey(ev, appCursor, bracketedPaste)
	if len(data) == 0 {
		return nil
	}
	return e.Send(paneID, string(data))
}
