package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
)

// The motion set each trait promises (app/bindings/trait_keys.json), as
// key sequence -> command.
var traitMotionKeys = map[string]map[string]string{
	"trait.nav":    {"j": "motion.down", "k": "motion.up", "g g": "motion.top", "G": "motion.bottom", "home": "motion.top", "end": "motion.bottom"},
	"trait.scroll": {"ctrl+d": "motion.half.down", "ctrl+u": "motion.half.up", "ctrl+f": "motion.page.down", "ctrl+b": "motion.page.up", "ctrl+e": "motion.scroll.down", "ctrl+y": "motion.scroll.up"},
	"trait.motion": {"}": "motion.block.next", "{": "motion.block.prev"},
	"trait.filter": {"/": "filter.start", "M": "filter.mode.cycle"},
}

// traitKeyExceptions are the (mode, trait, key) cells where a mode's own row
// at the same trait level keeps a different command (reasons in
// motionKeyOtherMeanings).
var traitKeyExceptions = map[string]bool{
	"picker trait.filter /":   true,
	"inspect trait.filter /":  true,
	"bindings trait.filter /": true,
}

// motionKeyOtherMeanings are the rows of content modes that give a key of
// the motion set another command, with the reason it differs there. A row
// scoped to the focused node's own scope beats the trait rows (it is the
// node's own meaning); an unscoped row serves nodes that declare no trait.
var motionKeyOtherMeanings = map[string]string{
	"bindings  }":             "keyboard view: next key layer (its node declares no motion trait)",
	"bindings  {":             "keyboard view: previous key layer",
	"code-view  }":            "the code viewer's big unit is the highlighted hunk; its text node declares no trait",
	"code-view  {":            "previous hunk",
	"code-view  /":            "the code viewer searches its text; its node declares no filter trait",
	"normal show }":           "a Show page's big unit is its region (show.region.next); a table inside it keeps its own } (trait.motion)",
	"normal show {":           "previous Show region",
	"record-page show }":      "the record page's big unit is its region (show.region.next)",
	"record-page show {":      "previous record page region",
	"page  }":                 "a reading page's big unit is its heading (canvas.heading.next)",
	"page  {":                 "previous heading",
	"normal jobs j":           "the Jobs list is a tabs node with its own scope (jobs) and selection",
	"normal jobs k":           "the Jobs list's own selection",
	"normal threads.page j":   "the empty threads list is a text node scoped threads.page (guarded !facts.threadsIndexShow)",
	"normal threads.page k":   "same, upward",
	"picker trait.filter /":   "picker.filter.start: the picker filters in its own query line",
	"inspect trait.filter /":  "inspect.filter.start: inspect filters in its own query line",
	"bindings trait.filter /": "bindings.filter.start: the bindings editor filters in its own query line",
}

// No row of a content mode gives a motion-set key another command unless it
// is listed in motionKeyOtherMeanings with its reason.
func TestMotionKeyOtherMeaningsAreListed(t *testing.T) {
	km, err := core.NewKeymap(Modes(), DefaultBindings())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, keys := range traitMotionKeys {
		for seq, cmd := range keys {
			want[seq] = cmd
		}
	}
	seen := map[string]bool{}
	for _, b := range DefaultBindings() {
		seq := strings.Join(b.Keys, " ")
		cmd, ok := want[seq]
		if !ok || b.Command == cmd || b.Mode == "browse" || !slices.Contains(km.ModeChain(b.Mode), "browse") {
			continue
		}
		cell := b.Mode + " " + b.Scope + " " + seq
		seen[cell] = true
		if _, listed := motionKeyOtherMeanings[cell]; !listed {
			t.Errorf("%s runs %s, not %s: list it in motionKeyOtherMeanings with the reason, or drop the row", cell, b.Command, cmd)
		}
	}
	for cell := range motionKeyOtherMeanings {
		if !seen[cell] {
			t.Errorf("motionKeyOtherMeanings lists %q but no row binds it", cell)
		}
	}
}

// resolveKeys resolves a key sequence in mode with chain, following
// pending prefixes.
func resolveKeys(km *core.Keymap, mode string, chain []core.ContextFrame, seq string) *core.Command {
	var in core.InputState
	for _, k := range strings.Fields(seq) {
		res := km.Resolve(core.KeyQuery{Mode: mode, Chain: chain, Key: k, Input: in})
		if res.Command != nil {
			return res.Command
		}
		in = res.Input
	}
	return nil
}

// Every content mode (base chain through browse) runs each trait's motion
// keys on a node that declares the trait, unless the mode keeps its own
// command at the same level (traitKeyExceptions); a new mode without base
// browse, or a new trait-scoped row that shadows a motion key, fails here.
func TestTraitMotionKeysInEveryContentMode(t *testing.T) {
	km, err := core.NewKeymap(Modes(), DefaultBindings())
	if err != nil {
		t.Fatal(err)
	}
	var content []string
	for _, m := range Modes() {
		if slices.Contains(km.ModeChain(m.Name), "browse") {
			content = append(content, m.Name)
		}
	}
	for _, want := range []string{ModeNormal, ModePicker, ModeForm, ModeOutline, ModeRecordPage, ModeReader, ModePage, ModeConfirm, ModeReminderAlerts} {
		if !slices.Contains(content, want) {
			t.Errorf("mode %s does not inherit browse (app/modes.json)", want)
		}
	}
	for _, mode := range content {
		for scope, keys := range traitMotionKeys {
			chain := []core.ContextFrame{{Scope: scope}, {Scope: "app"}}
			for seq, want := range keys {
				cell := mode + " " + scope + " " + seq
				got := resolveKeys(km, mode, chain, seq)
				if _, ok := traitKeyExceptions[cell]; ok {
					if got == nil || got.ID == want {
						t.Errorf("%s: listed as an exception but resolves to %v", cell, got)
					}
					continue
				}
				if got == nil || got.ID != want {
					t.Errorf("%s: got %v, want %s", cell, got, want)
				}
			}
		}
	}
}
