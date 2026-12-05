package main

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"ofam.dev/matomeru/app"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/configsources"
	"ofam.dev/ochazuke/core"
)

// exported is `mtm config export`: the effective settings and bindings.
func exported(t *testing.T) (map[string]any, []core.Binding) {
	t.Helper()
	out, stderr, code := runCLI(t, "config", "export")
	if code != 0 {
		t.Fatalf("mtm config export: %s", stderr)
	}
	var doc struct {
		Settings map[string]any `json:"settings"`
		Bindings []core.Binding `json:"bindings"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("mtm config export: %v\n%s", err, out)
	}
	return doc.Settings, doc.Bindings
}

func cliOK(t *testing.T, args ...string) string {
	t.Helper()
	out, stderr, code := runCLI(t, args...)
	if code != 0 {
		t.Fatalf("mtm %v: %s", args, stderr)
	}
	return out
}

// Editing a setting or a built-in binding record through the generic noun
// CLI changes the effective configuration (settings.json, bindings.json),
// `mtm binding check` reads it, the binding keeps its id, and undoing the
// change set puts the built-in back.
func TestDefinitionWritersCLI(t *testing.T) {
	servedCLI(t)
	cliOK(t, "setting", "edit", "ui.toast", "--field", "value=false")
	if settings, _ := exported(t); settings["ui.toast"] != false {
		t.Fatalf("ui.toast = %v after mtm setting edit", settings["ui.toast"])
	}

	row := app.DefaultBindings()[0]
	id := configsources.BindingID(data.ProvenanceBuiltin, row)
	cliOK(t, "binding", "edit", id, "--field", "hint=renamed")
	_, bindings := exported(t)
	if i := slices.IndexFunc(bindings, func(b core.Binding) bool { return b.Command == row.Command && b.Hint == "renamed" }); i < 0 {
		t.Fatalf("no effective %s row with the new hint", row.Command)
	}
	cliOK(t, "binding", "check")
	var rec struct {
		Fields map[string]any `json:"fields"`
	}
	if err := json.Unmarshal([]byte(cliOK(t, "binding", "get", id, "--format", "json")), &rec); err != nil ||
		rec.Fields["hint"] != "renamed" || rec.Fields[configsources.FieldOverrides] != true {
		t.Fatalf("binding %s = %v (%v)", id, rec.Fields, err)
	}

	var sets []struct {
		Number int64 `json:"number"`
	}
	if err := json.Unmarshal([]byte(cliOK(t, "change", "list", "--limit", "1", "--json")), &sets); err != nil || len(sets) != 1 {
		t.Fatalf("mtm change list: %v %v", sets, err)
	}
	cliOK(t, "mcp", "call", "data.undo", `{"changeSet":`+strconv.FormatInt(sets[0].Number, 10)+`}`)
	if _, bindings := exported(t); slices.ContainsFunc(bindings, func(b core.Binding) bool { return b.Hint == "renamed" }) {
		t.Fatal("the renamed row is still effective after undo")
	}
}
