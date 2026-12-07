package terminal_test

import (
	"testing"

	"ofam.dev/matomeru/subsystems/terminal"
	"ofam.dev/matomeru/subsystems/values"
)

func TestEncodeKey(t *testing.T) {
	cases := []struct {
		name string
		key  string
		text string
		want string
	}{
		{name: "printable", key: "g", text: "G", want: "G"},
		{name: "Unicode", key: "é", want: "é"},
		{name: "extended printable", text: "👩‍💻", want: "👩‍💻"},
		{name: "literal one rune paste", key: "paste", text: "x", want: "x"},
		{name: "multiline Unicode paste", key: "paste", text: "こんにちは\nhello\r\t世", want: "こんにちは\nhello\r\t世"},
		{name: "empty paste", key: "paste"},
		{name: "control space", key: "ctrl+space", want: "\x00"},
		{name: "control left bracket", key: "ctrl+[", want: "\x1b"},
		{name: "control backslash", key: "ctrl+\\", want: "\x1c"},
		{name: "control right bracket", key: "ctrl+]", want: "\x1d"},
		{name: "control text ignored", key: "ctrl+c", text: "c", want: "\x03"},
		{name: "enter", key: "enter", want: "\r"},
		{name: "tab", key: "tab", want: "\t"},
		{name: "backtab", key: "shift+tab", want: "\x1b[Z"},
		{name: "backspace", key: "backspace", want: "\x7f"},
		{name: "escape", key: "esc", want: "\x1b"},
		{name: "space", key: "space", want: " "},
		{name: "up", key: "up", want: "\x1b[A"},
		{name: "down", key: "down", want: "\x1b[B"},
		{name: "right", key: "right", want: "\x1b[C"},
		{name: "left", key: "left", want: "\x1b[D"},
		{name: "home", key: "home", want: "\x1b[H"},
		{name: "end", key: "end", want: "\x1b[F"},
		{name: "page up", key: "pgup", want: "\x1b[5~"},
		{name: "page down", key: "pgdown", want: "\x1b[6~"},
		{name: "delete", key: "delete", want: "\x1b[3~"},
		{name: "insert", key: "insert", want: "\x1b[2~"},
		{name: "f1", key: "f1", want: "\x1bOP"},
		{name: "f2", key: "f2", want: "\x1bOQ"},
		{name: "f3", key: "f3", want: "\x1bOR"},
		{name: "f4", key: "f4", want: "\x1bOS"},
		{name: "f5", key: "f5", want: "\x1b[15~"},
		{name: "f6", key: "f6", want: "\x1b[17~"},
		{name: "f7", key: "f7", want: "\x1b[18~"},
		{name: "f8", key: "f8", want: "\x1b[19~"},
		{name: "f9", key: "f9", want: "\x1b[20~"},
		{name: "f10", key: "f10", want: "\x1b[21~"},
		{name: "f11", key: "f11", want: "\x1b[23~"},
		{name: "f12", key: "f12", want: "\x1b[24~"},
		{name: "alt printable", key: "alt+x", want: "\x1bx"},
		{name: "alt typed Unicode", key: "alt+e", text: "é", want: "\x1bé"},
		{name: "alt special", key: "alt+backspace", want: "\x1b\x7f"},
		{name: "modified cursor key", key: "ctrl+left", want: "\x1b[1;5D"},
		{name: "unsupported key", key: "hyper+q"},
		{name: "empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := terminal.EncodeKey(values.KeyEvent{Key: tc.key, Text: tc.text})
			if string(got) != tc.want {
				t.Fatalf("EncodeKey = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEncodeControlLetters(t *testing.T) {
	for letter := byte('a'); letter <= 'z'; letter++ {
		key := "ctrl+" + string(letter)
		want := letter - 'a' + 1
		if got := terminal.EncodeKey(values.KeyEvent{Key: key}); len(got) != 1 || got[0] != want {
			t.Errorf("EncodeKey(%q) = %v, want [%d]", key, got, want)
		}
	}
}
