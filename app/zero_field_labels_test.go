package app

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// zfFieldKeys are the keys of the field chips, in order.
func zfFieldKeys(m *zeroFieldModal) (keys, args []string) {
	for _, r := range m.actions() {
		if r.Row == zfRowField {
			keys = append(keys, r.Keys)
			args = append(args, r.Cmd.Arg)
		}
	}
	return keys, args
}

// zfFieldHintColumns are the screen columns the field row's hint caps start
// at, per drawn line, read from the overlay's runs.
func zfFieldHintColumns(m *zeroFieldModal) [][]int {
	node := m.View(140, 60)
	runs := node.Find(views.ZeroFieldID).Props["runs"].([]ui.InlineRun)
	var lines [][]int
	var cur []int
	col, inFields := 0, false
	for _, r := range runs {
		text := r.Text
		if r.Kind == "badge" {
			text = r.Label
			if r.Tone == "match" && inFields {
				cur = append(cur, col)
			}
		}
		if r.Kind == "text" && col == 0 {
			inFields = strings.HasPrefix(r.Text, "FIELDS") || (inFields && strings.HasPrefix(r.Text, "  "))
		}
		if text == "\n" {
			if len(cur) > 0 {
				lines = append(lines, cur)
			}
			cur, col = nil, 0
			continue
		}
		col += utf8.RuneCountInString(text)
	}
	return append(lines, cur)
}

func zfAssertDistinct(t *testing.T, keys []string) {
	t.Helper()
	for i, k := range keys {
		for j, o := range keys {
			if i != j && strings.HasPrefix(o, k) {
				t.Fatalf("key %q is a prefix of (or equal to) %q", k, o)
			}
		}
	}
}

func zfAssertLabels(t *testing.T, keys []string) {
	t.Helper()
	for i, k := range keys {
		if k == "" || strings.ContainsAny(k, "0123456789") {
			t.Fatalf("label %q has a digit or is empty", k)
		}
		for j, o := range keys {
			if i != j && strings.HasPrefix(o, k) {
				t.Fatalf("label %q is a prefix of %q", k, o)
			}
		}
	}
}

// Field hints are letters only, unique, prefix-free, single letters first,
// start at the same screen columns, and typing one selects that field; with
// more fields than letters the extra labels are two letters.
func TestZeroFieldLetterLabelsAlignedAndJump(t *testing.T) {
	a, d := demoLegacy(t)
	d.Keys("1") // Panes: more fields than the alphabet has letters
	d.Keys("g", "z")
	m, ok := a.activeZeroFieldModal()
	if !ok {
		t.Fatalf("g z opened %q", a.Modal())
	}
	keys, args := zfFieldKeys(m)
	if len(keys) < 12 {
		t.Fatalf("want at least 12 fields, got %d", len(keys))
	}
	zfAssertLabels(t, keys)
	if len(keys[0]) != 1 {
		t.Fatalf("first label %q is not a single letter", keys[0])
	}
	alpha := len(m.zfFieldAlphabet())
	if len(keys) <= alpha {
		t.Fatalf("want more fields than the %d single keys, got %d", alpha, len(keys))
	}
	firsts := map[byte]bool{}
	for _, k := range keys {
		if len(k) > 2 {
			t.Fatalf("label %q is longer than two keys", k)
		}
		if len(k) == 2 {
			firsts[k[0]] = true
		}
	}
	if len(firsts) < 2 {
		t.Fatalf("two-key labels all start with the same key: %v", keys)
	}

	// With a field selected, values keep their fixed single keys, and the
	// whole visible set (actions, values, fields) is unique and prefix-free.
	var sel zeroFieldModal
	var all, values []string
	for _, f := range args { // the field offering the most values
		cand := *m
		cand.draft.SelectField(f)
		var vs []string
		for _, r := range cand.actions() {
			if r.Row == zfRowValue {
				vs = append(vs, r.Keys)
			}
		}
		if len(vs) > len(values) {
			sel, values = cand, vs
		}
	}
	for _, r := range sel.actions() {
		all = append(all, r.Keys)
	}
	if len(values) < 2 || !slices.Equal(values, zfValueHints[:len(values)]) {
		t.Fatalf("values are not the fixed keys: %v", values)
	}
	zfAssertDistinct(t, all)
	if fk, _ := zfFieldKeys(&sel); !slices.Equal(fk, keys) {
		t.Fatal("field labels changed when values appeared")
	}

	lines := zfFieldHintColumns(m)
	if len(lines) < 2 {
		t.Fatalf("want the fields on several lines, got %v", lines)
	}
	for _, l := range lines[1:] {
		for i, c := range l {
			if c != lines[0][i] {
				t.Fatalf("hint caps are ragged: line starts %v vs %v", l, lines[0])
			}
		}
	}

	for i, k := range keys {
		run := *m
		var res = run.press("")
		for _, ch := range strings.Split(k, "") {
			res = run.Handle(core.Command{ID: CmdZeroFieldKey, Args: map[string]any{"text": ch}})
		}
		if !res.Handled || run.draft.SelectedField != args[i] {
			t.Fatalf("typing %q selected %q, want %q", k, run.draft.SelectedField, args[i])
		}
	}
	d.Keys("esc")
}

// A small noun gets single-letter labels only; hints.fieldLabels=chord
// restores the earlier e-prefixed chord.
func TestZeroFieldLabelsSettingValues(t *testing.T) {
	a, d := demoLegacy(t)
	d.Keys("1")
	d.Keys("g", "z")
	m, _ := a.activeZeroFieldModal()
	small := *m
	small.fields = m.fields[:12]
	keys, _ := zfFieldKeys(&small)
	for _, k := range keys {
		if len(k) != 1 {
			t.Fatalf("12 fields should get single letters, got %v", keys)
		}
	}
	setSettingForTest(t, a, SetHintsFieldLabels, zfLabelsChord)
	keys, _ = zfFieldKeys(&small)
	if !strings.HasPrefix(keys[0], "e") || !strings.ContainsAny(strings.Join(keys, ""), "123456789") {
		t.Fatalf("chord mode did not restore e+digit labels: %v", keys)
	}
	d.Keys("esc")
}
