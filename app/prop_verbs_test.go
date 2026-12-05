package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/widgets/palette"
)

// An existing property verb runs on another property, of another noun,
// by passing args and nothing else: task.priority.cycle (a composed row
// over record.prop.cycle) cycles a note's authorKind and a task's
// readiness from a binding row, the palette with args, a composed verb's
// step (the call's args reach it), an actions.json-style call, the CLI's
// store operation and MCP; "$facts.field" in a binding row names the
// property under the cursor.
func TestPropVerbInjection(t *testing.T) {
	cfg := t.TempDir()
	rows := `[
	  {"mode":"normal","scope":"task","keys":["g","~"],"command":"task.priority.cycle","args":{"prop":"readiness"}},
	  {"mode":"record-page","scope":"show.field","keys":["g","~"],"command":"record.prop.cycle","args":{"prop":"$facts.field"}},
	  {"mode":"normal","scope":"show.field","keys":["g","~"],"command":"record.prop.cycle","args":{"prop":"$facts.field"}}
	]`
	if err := os.WriteFile(filepath.Join(cfg, bindingsFileName), []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	a, d := newJobsTestApp(t, ":memory:", Options{ConfigDir: cfg})
	task := jobsTestRecord(t, a, data.KindTask, map[string]any{"title": "Inject", "readiness": "raw"})
	note := jobsTestRecord(t, a, data.KindNote, map[string]any{"title": "A note", "authorKind": "owner"})
	text := func(ref core.Ref, prop string) string {
		t.Helper()
		rec, err := a.Store.Get(ref)
		if err != nil {
			t.Fatal(err)
		}
		return data.Text(a.Store.PropertyValue(*rec, prop))
	}
	send := func(id string, ref core.Ref, args map[string]any, source string) {
		t.Helper()
		d.Send(core.CommandEvent{Command: core.Command{ID: id, Target: &ref, Args: args, Source: source, Actor: User}})
	}

	// A binding row: g ~ runs task.priority.cycle on readiness (raw -> proposed).
	d.Keys("2")
	if ref, ok := a.subject(a.State(), core.Command{}); !ok || ref != task {
		t.Fatalf("focus %v, want %v", ref, task)
	}
	d.Keys("g", "~")
	if got := text(task, "readiness"); got != "proposed" {
		t.Fatalf("binding row: readiness %q, want proposed (status %q)", got, a.Status())
	}
	if text(task, "priority") != "" {
		t.Fatal("binding row changed priority")
	}

	// Another noun, through the engine's trigger (a composed verb's step and
	// MCP's app dispatch send the same command): owner -> agent -> system.
	send(CmdTaskPriorityCycle, note, map[string]any{"prop": "authorKind"}, "mcp")
	if got := text(note, "authorKind"); got != "agent" {
		t.Fatalf("injected prop on a note: authorKind %q (status %q)", got, a.Status())
	}
	// values gives the order: a subset, back again.
	send(CmdTaskPriorityCycle, note, map[string]any{"prop": "authorKind", "values": []any{"agent", "owner"}}, "mcp")
	if got := text(note, "authorKind"); got != "owner" {
		t.Fatalf("values subset: authorKind %q", got)
	}
	// record.star sets any property to any value.
	send("record.star", note, map[string]any{"prop": "authorKind", "value": "system"}, "custom.actions")
	if got := text(note, "authorKind"); got != "system" || a.Store.PropertyValue(mustGet(t, a, note), data.ColStarStatus) == "starred" {
		t.Fatalf("record.star with prop and value: authorKind %q", got)
	}

	// The palette with args: the generic verb's prop field.
	d.Keys("esc")
	runViaPaletteWithArgs(t, a, d, CmdRecordPropCycle, map[string]any{"prop": "readiness"})
	if got := text(task, "readiness"); got != "refined" {
		t.Fatalf("palette with prop: readiness %q (status %q)", got, a.Status())
	}

	// MCP: the generic tool on the note.
	box := mcpui.NewToolbox(a.Store, a.Router)
	raw, _ := json.Marshal(map[string]any{"kind": note.Kind, "id": note.ID, "prop": "authorKind"})
	if _, err := box.Call(context.Background(), User, mcpui.ToolPropCycle, raw); err != nil {
		t.Fatal(err)
	}
	if got := text(note, "authorKind"); got != "owner" {
		t.Fatalf("MCP data.prop.cycle: authorKind %q", got)
	}

	// The CLI's operation (mtm note prop cycle ID --prop authorKind).
	if _, _, err := a.Store.ApplyPropOp([]core.Ref{note}, data.PropOp{Op: data.PropCycle, Prop: "authorKind", Dir: -1}, User); err != nil {
		t.Fatal(err)
	}
	if got := text(note, "authorKind"); got != "system" {
		t.Fatalf("store cycle back: authorKind %q", got)
	}

	// The property under the cursor: one binding row with $facts.field.
	d.Send(core.CommandEvent{Command: core.Command{ID: "record.edit", Actor: User, Target: &task,
		Args: map[string]any{"field": "priority", "surface": EditSurfacePage}}})
	_ = d.Frame()
	d.Keys("g", "~")
	if got := text(task, "priority"); got != "P0" {
		t.Fatalf("$facts.field: priority %q, want P0 (status %q, focus %q)", got, a.Status(), a.Focus())
	}
}

// g P follows the task noun's own priority values: a value added to the
// enum is one g P reaches, with no list in Go or in the binding.
func TestPriorityCycleFollowsSchema(t *testing.T) {
	a, d := newJobsTestApp(t, ":memory:", Options{})
	reg := a.Store.Registry()
	schema, _ := reg.Get(data.KindTask)
	fields := slices.Clone(schema.Fields)
	for i, f := range fields {
		if f.Name == "priority" {
			f.Enum = append(slices.Clone(f.Enum), "P9")
			fields[i] = f
		}
	}
	schema.Fields = fields
	reg.Register(schema)
	ref := jobsTestRecord(t, a, data.KindTask, map[string]any{"title": "Schema order", "priority": "P5"})
	d.Keys("2")
	for _, want := range []string{"P9", "", "P0"} {
		d.Keys("g", "P")
		rec := mustGet(t, a, ref)
		if got := rec.Text("priority"); got != want {
			t.Fatalf("g P = %q, want %q (status %q)", got, want, a.Status())
		}
	}
}

// An actions.json action's verb args read "$args.<name>" from its form
// values through the reader composed verb steps use.
func TestCustomActionArgRefs(t *testing.T) {
	got := buildCustomVerbArgs(map[string]any{"prop": "$args.which", "value": "{{v}}", "values": []any{"$args.which"}},
		map[string]any{"which": "priority"}, map[string]string{"v": "P1"})
	if got["prop"] != "priority" || got["value"] != "P1" || got["values"].([]any)[0] != "priority" {
		t.Fatalf("args = %#v", got)
	}
}

func mustGet(t *testing.T, a *App, ref core.Ref) data.Record {
	t.Helper()
	rec, err := a.Store.Get(ref)
	if err != nil {
		t.Fatal(err)
	}
	return *rec
}

// runViaPaletteWithArgs opens the palette on entryID, types args into its
// argument form and runs it.
func runViaPaletteWithArgs(t *testing.T, a *App, d *Driver, entryID string, args map[string]any) {
	t.Helper()
	d.Keys(":")
	pm := a.activePalette()
	if pm == nil {
		t.Fatalf("no palette (modal %q)", a.Modal())
	}
	idx := slices.IndexFunc(pm.Model().Entries, func(e palette.Entry) bool { return e.Spec.ID == entryID })
	if idx < 0 {
		t.Fatalf("palette missing entry %q", entryID)
	}
	pm.Model().Picker.SetQuery("")
	pm.Model().Picker.Filtering = false
	pm.Model().Picker.SelectedIdx = idx
	pm.Model().Sync()
	if pm.Model().ActiveForm == nil {
		t.Fatalf("%s has no argument form", entryID)
	}
	for k, v := range args {
		pm.Model().ActiveForm.Values[k] = v
	}
	d.Keys("enter")
}
