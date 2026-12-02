package app

import (
	"fmt"
	"strings"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

const (
	// CmdKeyFeed feeds a key string through the engine as if it was typed.
	CmdKeyFeed = "key.feed"
	// CmdNorm is the palette name of key.feed (Vim's :normal).
	CmdNorm = "norm"
)

func keyFeedSpecs() []core.CommandSpec {
	params := []core.ParamSpec{{Name: "keys", Type: core.ParamString, Required: true,
		Description: `Keys to press: words are space-separated key names ("g z", "ctrl+n", "esc"), <esc> <enter> <space> <tab> <c-x> <a-x> <s-tab> <lt> forms work anywhere, and any other word is typed one key per character ("jjk<enter>")`}}
	return []core.CommandSpec{
		{ID: CmdKeyFeed, Description: "Press keys from a string through the keymap, bindings, modes and guards, as if typed", Params: params},
		{ID: CmdNorm, Description: "Press keys from a string as if typed (like Vim :normal; alias of key.feed)", Params: params},
	}
}

// keyFeed replays the parsed keys through Engine.ReplayKeys, the path macros use.
// macroReplay calls it for key.feed and norm.
func (a *App) keyFeed(s core.State, c core.Command) core.StepResult {
	keys, err := ParseKeys(c.Arg("keys"))
	if err != nil {
		a.say("%v", err)
		return core.Next(s)
	}
	if a.nav.replaying >= maxReplayDepth {
		a.say("keys feed themselves: stopped")
		return core.Next(s)
	}
	a.nav.replaying++
	defer func() { a.nav.replaying-- }()
	return a.Engine.ReplayKeys(s, func(st core.State) []core.ContextFrame {
		return ui.ContextChain(a.View(st), st.ActiveFrame().FocusID, a.Shell.AppFacts(st))
	}, keys)
}

var keyFeedNames = map[string]string{
	"esc": "esc", "escape": "esc", "enter": "enter", "return": "enter", "cr": "enter", "tab": "tab",
	"bs": "backspace", "backspace": "backspace", "up": "up", "down": "down", "left": "left", "right": "right",
	"s-tab": "shift+tab", "shift+tab": "shift+tab", "s-enter": "shift+enter", "shift+enter": "shift+enter",
	"pgup": "pgup", "pgdown": "pgdown", "home": "home", "end": "end", "delete": "delete", "del": "delete",
}

// ParseKeys turns a key string into key events: "g z", "jjk<enter>", "ctrl+n j".
func ParseKeys(src string) ([]core.KeyEvent, error) {
	var out []core.KeyEvent
	for _, word := range strings.Fields(src) {
		for word != "" {
			if word[0] == '<' {
				if end := strings.IndexByte(word, '>'); end > 1 {
					ev, err := namedKey(word[1:end])
					if err != nil {
						return nil, err
					}
					out = append(out, ev)
					word = word[end+1:]
					continue
				}
			}
			if ev, err := namedKey(word); err == nil {
				out = append(out, ev)
				break
			}
			r := []rune(word)
			out = append(out, printableKey(r[0]))
			word = string(r[1:])
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("norm: no keys given")
	}
	return out, nil
}

func printableKey(r rune) core.KeyEvent {
	if r == ' ' {
		return core.KeyEvent{Key: "space", Text: " "}
	}
	return core.KeyEvent{Key: string(r), Text: string(r)}
}

// namedKey parses one key name: space, a named key, ctrl+x, alt+x, c-x, a-x, lt.
func namedKey(name string) (core.KeyEvent, error) {
	lower := strings.ToLower(name)
	switch {
	case lower == "space":
		return printableKey(' '), nil
	case lower == "lt":
		return printableKey('<'), nil
	case keyFeedNames[lower] != "":
		return core.KeyEvent{Key: keyFeedNames[lower]}, nil
	}
	for _, p := range []struct{ short, long string }{{"c-", "ctrl+"}, {"a-", "alt+"}, {"m-", "alt+"}, {"ctrl+", "ctrl+"}, {"alt+", "alt+"}} {
		if rest, ok := strings.CutPrefix(lower, p.short); ok && len([]rune(rest)) == 1 {
			return core.KeyEvent{Key: p.long + rest}, nil
		}
	}
	return core.KeyEvent{}, fmt.Errorf("norm: unknown key %q", name)
}
