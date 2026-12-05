package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
	"ofam.dev/ochazuke/core"
)

// The user's rows of the keymap tests: one scoped to a noun, one running a
// command no registry knows.
const linkBindings = `[
	{"mode": "normal", "keys": ["g", "z", "1"], "command": "app.about", "scope": "task"},
	{"mode": "normal", "keys": ["g", "z", "2"], "command": "zz.no.such.verb"}
]`

// linkConfig is a configuration directory with settings.json holding
// settings and bindings.json the rows above.
func linkConfig(t *testing.T, settings string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{settingsFileName: settings, bindingsFileName: linkBindings} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func memoryStore(t *testing.T) *data.Store {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

// linkApp is an app over a memory store and linkConfig.
func linkApp(t *testing.T, settings string) *App {
	t.Helper()
	a, err := New(memoryStore(t), Options{ConfigDir: linkConfig(t, settings)})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// relationVia is the meta list key of ref's relation of relKind to other.
func relationVia(t *testing.T, store *data.Store, ref core.Ref, relKind string, other core.Ref, key string) []string {
	t.Helper()
	rels, err := store.Related(ref, relKind, data.Outgoing)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range rels {
		if rel.To == other {
			var out []string
			for _, v := range rel.Meta[key].([]any) {
				out = append(out, v.(string))
			}
			return out
		}
	}
	return nil
}

func userRow(t *testing.T, a *App, verb string) data.Record {
	t.Helper()
	for _, rec := range listDefinitions(t, a, kindBinding) {
		if ref, _ := data.AsRef(rec.Fields["verb"]); ref.ID == verb {
			return rec
		}
	}
	t.Fatalf("no binding runs %s", verb)
	return data.Record{}
}

// A verb acts on a noun by its spec's meta, its namespace and the scope of
// a row that runs it, and takes the nouns its params' refKinds name; each
// end serves the relation.
func TestVerbActsOnAndTakesNouns(t *testing.T) {
	a := linkApp(t, `{}`)
	listDefinitions(t, a, kindVerb)
	pane, task := core.Ref{Kind: kindNoun, ID: "pane"}, core.Ref{Kind: kindNoun, ID: "task"}

	pin := core.Ref{Kind: kindVerb, ID: "pane.pin"}
	if via := relationVia(t, a.Store, pin, relActsOn, pane, "via"); !slices.Equal(via, []string{viaMeta, viaNamespace}) {
		t.Errorf("pane.pin acts on pane via %v, want meta and namespace", via)
	}
	if params := relationVia(t, a.Store, pin, relTakes, pane, "params"); !slices.Equal(params, []string{"pane"}) {
		t.Errorf("pane.pin takes pane by %v, want its pane param", params)
	}
	about := core.Ref{Kind: kindVerb, ID: "app.about"}
	if via := relationVia(t, a.Store, about, relActsOn, task, "via"); !slices.Equal(via, []string{viaScope}) {
		t.Errorf("app.about acts on task via %v, want the scope of its row", via)
	}
	if got := relationEnds(t, a.Store, pane, relActsOn, data.Incoming); !slices.Contains(got, "verb:pane.pin") {
		t.Errorf("noun:pane is acted on by %v, want pane.pin", got)
	}
	if got := relationEnds(t, a.Store, pane, relTakes, data.Incoming); !slices.Contains(got, "verb:pane.pin") {
		t.Errorf("noun:pane is taken by %v, want pane.pin", got)
	}
}

// A row runs its verb, works in its mode and is scoped to its scope record
// (which names the noun, scope_source_test.go); the verb's Show page lists it under Bound to; a row running
// an unknown command is dangling; a verb no key reaches has no binding.
func TestBindingRunsVerb(t *testing.T) {
	a := linkApp(t, `{}`)
	row := userRow(t, a, "app.about")
	ref := row.Ref()
	if got := relationEnds(t, a.Store, ref, "", data.Outgoing); !slices.Contains(got, "verb:app.about") ||
		!slices.Contains(got, "mode:normal") || !slices.Contains(got, "scope:task") {
		t.Errorf("binding %s relates to %v, want its verb, mode and scope", ref.ID, got)
	}
	if row.Text("dangling") != "false" {
		t.Errorf("a row running app.about is dangling: %+v", row.Fields)
	}
	if dangling := userRow(t, a, "zz.no.such.verb"); dangling.Text("dangling") != "true" {
		t.Errorf("a row running an unknown command = %+v, want dangling", dangling.Fields)
	}

	// With no TUI (the CLI, MCP): the verb's Show page lists the row under
	// Bound to, and data.related serves the noun the verb acts on.
	store := memoryStore(t)
	ServeSources(store, linkConfig(t, `{}`))
	snap, err := store.LoadShowSnapshot(core.Ref{Kind: kindVerb, ID: "app.about"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(snap.Sections, func(s data.ShowSection) bool {
		return s.RelKind == relRuns && s.Title == "Bound to" && slices.ContainsFunc(s.Links, func(l data.ShowLink) bool { return l.Ref == ref })
	}) {
		t.Error("the Show page of verb:app.about has no Bound to section holding the row")
	}
	rel, err := mcpui.NewDataTools(store).Related(mcpui.RelatedArgs{Kind: kindNoun, ID: "task", Relation: relActsOn, Direction: "in"})
	if err != nil || !slices.ContainsFunc(rel.Records, func(r data.Record) bool { return r.ID == "app.about" }) {
		t.Errorf("data.related noun:task actsOn in = %+v (%v), want app.about", rel, err)
	}

	for _, rec := range listDefinitions(t, a, kindVerb) {
		if rec.Text("bound") != "false" {
			continue
		}
		if got := relationEnds(t, a.Store, rec.Ref(), relRuns, data.Incoming); len(got) != 0 {
			t.Errorf("unbound verb %s is run by %v", rec.ID, got)
		}
		return
	}
	t.Error("no unbound verb to check")
}

// Verb records count their runs (tallied as the dispatch logs them) and the
// change sets that name them, and follow a later run; verbs.usageScan off
// leaves them out.
func TestVerbUsage(t *testing.T) {
	runs := func(a *App) data.Record {
		for _, rec := range listDefinitions(t, a, kindVerb) {
			if rec.ID == "app.about" {
				return rec
			}
		}
		t.Fatal("no verb app.about")
		return data.Record{}
	}
	run := func(a *App) {
		a.recordActionLog(&data.ActionLogEntry{Command: "app.about", At: time.Now()}, 0)
		rec, _, err := a.Store.Create(data.CreateInput{Kind: "task", Fields: map[string]any{"title": "one"}}, usageActor)
		if err != nil {
			t.Fatal(err)
		}
		patch := []data.PatchInput{{Ref: rec.Ref(), Fields: map[string]any{"title": "two"}}}
		if _, err := a.Store.PatchMany(patch, "app.about", "", usageActor); err != nil {
			t.Fatal(err)
		}
	}

	a := linkApp(t, `{}`)
	if got := runs(a).Text("runCount"); got != "0" {
		t.Fatalf("runCount before any run = %s, want 0", got)
	}
	run(a)
	run(a)
	if rec := runs(a); rec.Text("runCount") != "2" || rec.Text("lastRunAt") == "" || rec.Text("changeSetCount") != "2" {
		t.Errorf("after two runs = %+v, want runCount 2, lastRunAt and changeSetCount 2", rec.Fields)
	}

	off := linkApp(t, `{"verbs.usageScan": false}`)
	run(off)
	if got := runs(off).Text("runCount"); got != "" {
		t.Errorf("runCount with the scan off = %s, want none", got)
	}
}
