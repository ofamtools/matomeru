package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// The ui.tweak noun from the CLI with no TUI: `mtm tweak` (an alias of
// ui.tweak) edits tweaks.json, and the composed verbs named after the noun
// run as `mtm tweak <verb>` and `mtm do <verb> <ref>` through the app's
// one trigger: load, publish, discard (undone by mtm undo), unload.
func TestTweakCLILifecycle(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("MTM_CONFIG_DIR", cfg)
	db := filepath.Join(t.TempDir(), "mtm.db")
	cli := func(args ...string) string {
		t.Helper()
		out, errOut, code := runCLI(t, append([]string{"--db", db}, args...)...)
		if code != 0 {
			t.Fatalf("mtm %s: code %d out %q err %q", strings.Join(args, " "), code, out, errOut)
		}
		return out
	}
	show := func() map[string]any {
		t.Helper()
		var shown struct {
			Fields map[string]any `json:"fields"`
		}
		if err := json.Unmarshal([]byte(cli("tweak", "show", "mine", "--json")), &shown); err != nil {
			t.Fatal(err)
		}
		return shown.Fields
	}

	cli("tweak", "edit", "mine", "rules", `[{"id":"work.table","set":{"props.scrollOff":0}}]`)
	cli("tweak", "load", "mine")
	if f := show(); f["loaded"] != true || f["loadedAt"] == nil || f["dirty"] != true {
		t.Fatalf("after load: %v", f)
	}
	cli("tweak", "publish", "mine")
	if f := show(); f["dirty"] != false {
		t.Fatalf("after publish: %v", f)
	}
	cli("tweak", "edit", "mine", "rules", `[]`)
	cli("do", "ui.tweak.discard", "ui.tweak:mine")
	if f := show(); f["dirty"] != false || len(f["rules"].([]any)) != 1 {
		t.Fatalf("after discard: %v", f)
	}
	var changes []struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal([]byte(cli("change", "list", "--json")), &changes); err != nil || len(changes) == 0 {
		t.Fatalf("change list: %v", err)
	}
	cli("undo", "--change", fmt.Sprint(changes[0].Number))
	if f := show(); f["dirty"] != true {
		t.Fatalf("after undo of discard: %v", f)
	}
	cli("ui.tweak", "unload", "mine")
	if f := show(); f["loaded"] == true {
		t.Fatalf("after unload: %v", f)
	}
	if _, _, code := runCLI(t, "--db", db, "do", "no.such.verb"); code == 0 {
		t.Fatal("mtm do with an unknown verb succeeded")
	}
}
