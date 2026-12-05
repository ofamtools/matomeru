package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/input"
)

// The text-editing keys are bound once, as Readline rows on the text-entry
// base mode (bindings/manifest.json, modes.json), and every typing mode
// inherits that base. These tests keep it that way.

// typingModes returns the modes a person types text in: every mode that binds
// the paste class (pasted text has to land in a text input).
func typingModes(rows []core.Binding) []string {
	var out []string
	for _, b := range rows {
		if b.Class == core.ClassPaste && b.Mode != "" && !slices.Contains(out, b.Mode) {
			out = append(out, b.Mode)
		}
	}
	slices.Sort(out)
	return out
}

func defaultKeymap(t *testing.T) *core.Keymap {
	t.Helper()
	km, err := core.NewKeymap(Modes(), DefaultBindings())
	if err != nil {
		t.Fatal(err)
	}
	return km
}

// TestTypingModesInheritTextEntry fails when a typing mode does not have the
// text-entry base in its chain, so it would miss the shared editing rows.
func TestTypingModesInheritTextEntry(t *testing.T) {
	km := defaultKeymap(t)
	modes := typingModes(DefaultBindings())
	if len(modes) < 10 {
		t.Fatalf("found only %d typing modes (%v); the paste-class probe is broken", len(modes), modes)
	}
	for _, m := range modes {
		if !slices.Contains(km.ModeChain(m), input.TextEntryMode) {
			t.Errorf("typing mode %q has chain %v; give it \"base\": %q in app/modes.json", m, km.ModeChain(m), input.TextEntryMode)
		}
	}
}

// TestEditingCommandsBoundOnceOnTextEntry fails when an editing command is
// bound anywhere but the text-entry base at any scope: per mode, per field,
// per modal or per component.
func TestEditingCommandsBoundOnceOnTextEntry(t *testing.T) {
	for _, b := range DefaultBindings() {
		if !input.IsReadlineCommand(b.Command) {
			continue
		}
		if b.Mode != input.TextEntryMode || b.Scope != "" {
			t.Errorf("row %v -> %s is bound in mode %q scope %q; editing commands are bound once, on mode %q with no scope (ochazuke widgets/input/readline_bindings.json)",
				b.Keys, b.Command, b.Mode, b.Scope, input.TextEntryMode)
		}
	}
}

// TestTypingModesKeepTheEditingKeys resolves every Readline key in every
// typing mode with the default settings and fails when a mode's own row takes
// the key away from the editing command (an unguarded collision).
func TestTypingModesKeepTheEditingKeys(t *testing.T) {
	km := defaultKeymap(t)
	facts := map[string]any{"readlinePriority": true, "filterScrollMotions": false}
	for _, m := range typingModes(DefaultBindings()) {
		for _, rb := range input.ReadlineBindings(input.TextEntryMode, "") {
			key := rb.Keys[0]
			res := km.Resolve(core.KeyQuery{Chain: []core.ContextFrame{{Facts: facts}}, Mode: m, Key: key})
			if res.Command == nil || res.Command.ID != rb.Command {
				got := "nothing"
				if res.Command != nil {
					got = res.Command.ID
				}
				t.Errorf("mode %s: %s runs %s, want %s", m, key, got, rb.Command)
			}
		}
	}
}

// pressKey sends a key the way the terminal reports it, so the name goes
// through the same translation and keymap as a real key press.
func pressKey(d *Driver, name string) {
	parts := strings.Split(name, "+")
	base := parts[len(parts)-1]
	var mod tea.KeyMod
	for _, p := range parts[:len(parts)-1] {
		switch p {
		case "ctrl":
			mod |= tea.ModCtrl
		case "alt":
			mod |= tea.ModAlt
		case "shift":
			mod |= tea.ModShift
		}
	}
	codes := map[string]rune{
		"home": tea.KeyHome, "end": tea.KeyEnd, "left": tea.KeyLeft, "right": tea.KeyRight,
		"backspace": tea.KeyBackspace, "delete": tea.KeyDelete,
	}
	if c, ok := codes[base]; ok {
		d.Send(tea.KeyPressMsg{Code: c, Mod: mod})
		return
	}
	msg := tea.KeyPressMsg{Code: []rune(base)[0], Mod: mod}
	if mod == 0 {
		msg.Text = base
	}
	d.Send(msg)
}

// typedInput is one text input reached through the app's own keys.
type typedInput struct {
	name  string
	mode  string
	open  func(t *testing.T, a *App, d *Driver)
	state func(a *App) (value string, cursor int)
}

func typedInputs() []typedInput {
	return []typedInput{
		{"filter bar", ModeFilter, func(t *testing.T, a *App, d *Driver) {
			a.cfg.userSettings[SetWorkTasksLayout] = WorkTasksLayoutTable
			a.reloadSettings()
			d.Keys("2", "/")
		}, func(a *App) (string, int) {
			f, _ := a.activeFilterable(a.State()) // the typed line: a preview until enter
			return f.FilterQuery(), a.nav.filterLine.Cursor
		}},
		{"form text field", ModeFormEdit, func(t *testing.T, a *App, d *Driver) {
			d.Keys("2", "n", "i")
		}, func(a *App) (string, int) {
			fm := a.topFormModal().Model()
			v, _ := fm.Values["title"].(string)
			return v, fm.Cursor()
		}},
		{"command palette (picker filter)", ModePickerFilter, func(t *testing.T, a *App, d *Driver) {
			d.Keys(":")
		}, func(a *App) (string, int) {
			p := a.activePalette().Model().Picker
			return p.Query, p.QueryCursor()
		}},
		{"command line", ModeCommandLine, func(t *testing.T, a *App, d *Driver) {
			browseTo(t, a, d, mkRec(t, a, data.KindTask, map[string]any{"title": "typing target"}))
			d.Keys("!")
		}, func(a *App) (string, int) {
			cl := a.activeCommandLine().Model()
			return cl.Value(), cl.CursorX
		}},
		{"composer", ModeComposer, func(t *testing.T, a *App, d *Driver) {
			d.Keys("1", "c")
		}, func(a *App) (string, int) {
			cm := a.activeRichComposer()
			return cm.in.Value(), cm.in.Cursor()
		}},
	}
}

// editingKeyCase is what one editing command does to "foo bar baz" with the
// cursor after "foo b". before names keys pressed first (a kill for yank).
type editingKeyCase struct {
	before []string
	value  string
	cursor int
}

var editingKeyCases = map[string]editingKeyCase{
	input.CmdLineStart:       {nil, "foo bar baz", 0},
	input.CmdLineEnd:         {nil, "foo bar baz", 11},
	input.CmdCharLeft:        {nil, "foo bar baz", 4},
	input.CmdCharRight:       {nil, "foo bar baz", 6},
	input.CmdWordLeft:        {nil, "foo bar baz", 4},
	input.CmdWordRight:       {nil, "foo bar baz", 7},
	input.CmdBackspace:       {nil, "foo ar baz", 4},
	input.CmdDeleteChar:      {nil, "foo br baz", 5},
	input.CmdKillWordBack:    {nil, "foo ar baz", 4},
	input.CmdKillWordForward: {nil, "foo b baz", 5},
	input.CmdKillLineBack:    {nil, "ar baz", 0},
	input.CmdKillLineForward: {nil, "foo b", 5},
	input.CmdTranspose:       {nil, "foo abr baz", 6},
	input.CmdYankKill:        {[]string{"alt+d"}, "foo bar baz", 7},
}

// TestEveryEditingKeyWorksInEveryTextInput types into a filter bar, a form
// text field, the command palette's query, the command line and the composer,
// and presses every key of the shared Readline rows in each, with the same
// assertions for all of them.
func TestEveryEditingKeyWorksInEveryTextInput(t *testing.T) {
	const text = "foo bar baz"
	rows := input.ReadlineBindings(input.TextEntryMode, "")
	for _, ti := range typedInputs() {
		t.Run(ti.name, func(t *testing.T) {
			a, d := demoLegacy(t)
			ti.open(t, a, d)
			if a.Mode() != ti.mode {
				t.Fatalf("opened mode %q, want %q", a.Mode(), ti.mode)
			}
			for _, rb := range rows {
				key := rb.Keys[0]
				want, ok := editingKeyCases[rb.Command]
				if !ok {
					t.Fatalf("no case for %s (%s)", rb.Command, key)
				}
				pressKey(d, "ctrl+e")
				pressKey(d, "ctrl+u")
				d.Type(text)
				pressKey(d, "ctrl+a")
				for range 5 {
					pressKey(d, "right")
				}
				for _, k := range want.before {
					pressKey(d, k)
				}
				pressKey(d, key)
				if a.Mode() != ti.mode {
					t.Fatalf("%s left mode %q for %q", key, ti.mode, a.Mode())
				}
				if v, c := ti.state(a); v != want.value || c != want.cursor {
					t.Errorf("%s (%s): (%q, %d), want (%q, %d)", key, rb.Command, v, c, want.value, want.cursor)
				}
			}
		})
	}
}
