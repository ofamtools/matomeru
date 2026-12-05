package configsources

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func nodeWriter(t *testing.T, dir string, base map[string]map[string]any, target string) NodeWriter {
	t.Helper()
	w := NewNodeWriter(dir, func() time.Time { return time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC) })
	w.Target = func() string { return target }
	w.Base = func(id string) (map[string]any, bool) { b, ok := base[id]; return b, ok }
	return w
}

// activeRules reads the active tweak's name and rules from tweaks.json.
func activeRules(t *testing.T, w NodeWriter) (string, []map[string]any) {
	t.Helper()
	name, entry, err := w.active()
	if err != nil {
		t.Fatal(err)
	}
	return name, rulesOf(entry)
}

// A node write with no active tweak creates "working", makes it active and
// loads it; the write is one rule path, and the writer owns it back.
// Object fields are diffed against the presenter's value, setting a value
// back to the presenter's drops its path, and clearing tweakedFields resets
// the node.
func TestNodeWriterWritesRulesOfTheActiveTweak(t *testing.T) {
	dir := t.TempDir()
	base := map[string]map[string]any{"work.table": {"kind": "table", "scope": "work", "title": "Work", "props": map[string]any{"scrollOff": float64(3), "wrap": true}}}
	w := nodeWriter(t, dir, base, TweakTargetNode)

	if err := w.Write("node", "work.table", map[string]any{"props.scrollOff": float64(0)}, nil); err != nil {
		t.Fatal(err)
	}
	name, rules := activeRules(t, w)
	if name != WorkingTweak || len(rules) != 1 || rules[0]["id"] != "work.table" || setOf(rules[0])["props.scrollOff"] != float64(0) {
		t.Fatalf("active %q rules %v, want working with one props.scrollOff rule", name, rules)
	}
	tw := tweakFields(t, w.Tweaks, WorkingTweak)
	if tw[TweakLoaded] != true || tw[TweakActive] != true || tw[TweakLoadedAt] == "" {
		t.Fatalf("working tweak = %v, want loaded and active", tw)
	}
	served, owned, ok, err := w.Current("node", "work.table")
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	props := served["props"].(map[string]any)
	if props["scrollOff"] != float64(0) || props["wrap"] != true || owned["props.scrollOff"] != float64(0) {
		t.Fatalf("served props %v owned %v", props, owned)
	}
	if paths := owned[NodeTweakedFields].([]any); len(paths) != 1 || paths[0] != "props.scrollOff" {
		t.Fatalf("tweakedFields = %v", owned[NodeTweakedFields])
	}

	// A whole object: only the changed key becomes a path.
	if err := w.Write("node", "work.table", map[string]any{"props": map[string]any{"scrollOff": float64(3), "wrap": false}, "title": "Work"}, nil); err != nil {
		t.Fatal(err)
	}
	_, rules = activeRules(t, w)
	if set := setOf(rules[0]); len(set) != 1 || set["props.wrap"] != false {
		t.Fatalf("set after object write = %v, want only props.wrap", set)
	}
	// Presenter values everywhere: the rule goes.
	if err := w.Write("node", "work.table", map[string]any{"props": map[string]any{"scrollOff": float64(3), "wrap": true}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, rules = activeRules(t, w); len(rules) != 0 {
		t.Fatalf("rules after writing the presenter's values = %v", rules)
	}
	// A key left out of an object removes it from the node's JSON; clearing
	// tweakedFields resets the node.
	if err := w.Write("node", "work.table", map[string]any{"props": map[string]any{"scrollOff": float64(3)}, "title": "Mine"}, nil); err != nil {
		t.Fatal(err)
	}
	_, rules = activeRules(t, w)
	if u := unsetOf(rules[0]); len(u) != 1 || u[0] != "props.wrap" || setOf(rules[0])["title"] != "Mine" {
		t.Fatalf("rule = %v, want unset props.wrap and title Mine", rules[0])
	}
	if err := w.Write("node", "work.table", nil, []string{NodeTweakedFields}); err != nil {
		t.Fatal(err)
	}
	if _, rules = activeRules(t, w); len(rules) != 0 {
		t.Fatalf("rules after reset = %v", rules)
	}
}

// tweak.defaultTarget picks the rule's match: scope and kind write a when
// over the node; an item that shows a record follows the record.
func TestNodeWriterTargets(t *testing.T) {
	base := map[string]map[string]any{
		"work.table":    {"kind": "table", "scope": "work"},
		"work.table#41": {"kind": "item", "ref": map[string]any{"kind": "task", "id": "T-12"}},
	}
	for _, tc := range []struct {
		target, id, wantID, wantWhen string
	}{
		{TweakTargetNode, "work.table", "work.table", ""},
		{TweakTargetScope, "work.table", "", `node.scope == "work"`},
		{TweakTargetKind, "work.table", "", `node.kind == "table"`},
		{TweakTargetNode, "work.table#41", "", `node.ref.kind == "task" && node.ref.id == "T-12"`},
	} {
		w := nodeWriter(t, t.TempDir(), base, tc.target)
		if err := w.Write("node", tc.id, map[string]any{"tone": "accent"}, nil); err != nil {
			t.Fatal(err)
		}
		_, rules := activeRules(t, w)
		if len(rules) != 1 || (rules[0]["id"] != nil) != (tc.wantID != "") || rules[0]["when"] != nilIfEmpty(tc.wantWhen) {
			t.Errorf("%s %s: rules %v, want id %q when %q", tc.target, tc.id, rules, tc.wantID, tc.wantWhen)
		}
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Through the store: a node patch is an OpSource change written to
// tweaks.json, and undo takes it back out (the writer never writes the
// store, so it is safe inside the store's own write).
func TestNodeWriterThroughStoreUndo(t *testing.T) {
	dir := t.TempDir()
	store, err := data.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.Registry().Register(data.Schema{Kind: "node", Title: "Node", Plural: "Nodes", SummaryField: "id", RecordSource: ViewSourceName,
		Fields: []data.FieldSpec{{Name: "kind", Type: core.ParamString}, {Name: "props", Type: "object"}, {Name: NodeTweakedFields, Type: "list"}}})
	reg := Standard(dir, time.Now)
	store.SetRecordWriters(reg.Lookup)
	ref := core.Ref{Kind: "node", ID: "work.table"}
	actor := core.Actor{Kind: "user", ID: "test"}
	if _, _, err := store.Create(data.CreateInput{Kind: ref.Kind, ID: ref.ID, Fields: map[string]any{"kind": "table"}, SourceOwned: map[string]bool{"kind": true}}, actor); err != nil {
		t.Fatal(err)
	}
	w := reg.Lookup(ViewSourceName).(NodeWriter)
	_, cs, err := store.ApplyProps(ref, map[string]any{"props": map[string]any{"scrollOff": float64(0)}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, rules := activeRules(t, w); len(rules) != 1 || setOf(rules[0])["props.scrollOff"] != float64(0) {
		t.Fatalf("rules after patch = %v", rules)
	}
	if _, err := store.Undo(cs.Number, actor); err != nil {
		t.Fatal(err)
	}
	if _, rules := activeRules(t, w); len(rules) != 0 {
		t.Fatalf("rules after undo = %v, want none", rules)
	}
}

// tweak.defaultTarget is read from settings.json, else the bundled
// default the caller injects.
func TestNodeWriterTargetSetting(t *testing.T) {
	dir := t.TempDir()
	w := Standard(dir, time.Now).WithSettingDefaults(func(name string) any {
		return map[string]any{TweakTargetSetting: TweakTargetKind}[name]
	}).Lookup(ViewSourceName).(NodeWriter)
	if got := w.target(); got != TweakTargetKind {
		t.Fatalf("default target = %q, want the injected kind", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"tweak.defaultTarget": "scope"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := w.target(); got != TweakTargetScope {
		t.Fatalf("target with settings.json = %q, want scope", got)
	}
}
