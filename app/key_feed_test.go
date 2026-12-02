package app

import (
	"testing"

	"ofam.dev/ochazuke/core"
)

// TestNormFeedsKeysLikeTyping: norm "2 j j g z" lands in the same page, focus
// and mode as typing those keys, and ParseKeys reads the <enter> and <c-x> forms.
func TestNormFeedsKeysLikeTyping(t *testing.T) {
	typed, td := demoLegacy(t)
	td.Keys("2", "j", "j", "g", "z")

	fed, _ := demoLegacy(t)
	step := fed.Engine.Step(fed.State(), nil, core.CommandEvent{Command: core.Command{
		ID: CmdNorm, Args: map[string]any{"keys": "2 j j g z"}, Actor: User}})
	fed.Shell.State = step.State

	if fed.Mode() != typed.Mode() || fed.Focus() != typed.Focus() || fed.Modal() != typed.Modal() {
		t.Fatalf("norm: mode %q focus %q modal %q; typed: mode %q focus %q modal %q",
			fed.Mode(), fed.Focus(), fed.Modal(), typed.Mode(), typed.Focus(), typed.Modal())
	}
	if typed.Mode() == ModeNormal {
		t.Fatalf("g z did not leave normal mode; the comparison proves nothing")
	}

	keys, err := ParseKeys("jjk<enter> <c-x> ctrl+n <lt>")
	if err != nil || len(keys) != 7 || keys[3].Key != "enter" || keys[4].Key != "ctrl+x" || keys[5].Key != "ctrl+n" || keys[6].Text != "<" {
		t.Fatalf("ParseKeys = %+v, %v", keys, err)
	}
}
