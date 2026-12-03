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

var usageActor = core.Actor{Kind: "agent", ID: "test"}

// usageApp is an app over a memory store with settings.json holding body.
func usageApp(t *testing.T, settings string) *App {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFileName), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(store, Options{ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func createTask(t *testing.T, store *data.Store, fields map[string]any) {
	t.Helper()
	if _, _, err := store.Create(data.CreateInput{Kind: "task", Fields: fields}, usageActor); err != nil {
		t.Fatal(err)
	}
}

func fieldsByID(t *testing.T, a *App) map[string]data.Record {
	t.Helper()
	out := map[string]data.Record{}
	for _, rec := range listDefinitions(t, a, kindField) {
		out[rec.ID] = rec
	}
	return out
}

// relationEnds lists the far ends of ref's relations of relKind in dir.
func relationEnds(t *testing.T, store *data.Store, ref core.Ref, relKind string, dir data.RelationDir) []string {
	t.Helper()
	rels, err := store.Related(ref, relKind, dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, rel := range rels {
		out = append(out, data.RefText(rel.Other(ref)))
	}
	return out
}

// Every prop is a field record: an undeclared prop set on a record is one
// (declared false) its noun uses, a declared field nobody set is declared
// and not used, a record column is declared, a ref field points at its
// noun, and the counts follow a later write.
func TestFieldRecordsFollowProps(t *testing.T) {
	a := usageApp(t, `{}`)
	createTask(t, a.Store, map[string]any{"title": "one", "zzExtra": "x"})
	fields := fieldsByID(t, a)

	extra := fields["task.zzExtra"]
	if extra.Text("declared") != "false" || extra.Text("used") != "true" || extra.Text("usedCount") != "1" || extra.Text("type") != "string" {
		t.Fatalf("task.zzExtra = %+v, want an undeclared used string prop", extra.Fields)
	}
	unused := fields["task.defaultContextMd"]
	if unused.Text("declared") != "true" || unused.Text("used") != "false" {
		t.Fatalf("task.defaultContextMd = %+v, want declared and unused", unused.Fields)
	}
	if col := fields["task.starStatus"]; col.Text("universal") != "true" || col.Text("declared") != "true" || col.Text("key") != "*.starStatus" {
		t.Fatalf("task.starStatus = %+v, want a declared universal property with key *.starStatus", col.Fields)
	}

	task := core.Ref{Kind: kindNoun, ID: "task"}
	declares := relationEnds(t, a.Store, task, relDeclares, data.Outgoing)
	uses := relationEnds(t, a.Store, task, relUses, data.Outgoing)
	if !slices.Contains(declares, "field:task.defaultContextMd") || slices.Contains(uses, "field:task.defaultContextMd") {
		t.Errorf("declared, unused field: declares=%v uses=%v", declares, uses)
	}
	if !slices.Contains(uses, "field:task.zzExtra") || slices.Contains(declares, "field:task.zzExtra") {
		t.Errorf("undeclared, used prop: declares=%v uses=%v", declares, uses)
	}
	if got := relationEnds(t, a.Store, core.Ref{Kind: kindField, ID: "task.parent"}, relTargets, data.Outgoing); !slices.Equal(got, []string{"noun:task"}) {
		t.Errorf("task.parent targets %v, want noun:task", got)
	}
	if got := relationEnds(t, a.Store, core.Ref{Kind: kindField, ID: "task.zzExtra"}, "", data.Incoming); !slices.Equal(got, []string{"noun:task"}) {
		t.Errorf("task.zzExtra incoming %v, want its noun using it", got)
	}

	createTask(t, a.Store, map[string]any{"title": "two", "zzExtra": "y"})
	if got := fieldsByID(t, a)["task.zzExtra"].Text("usedCount"); got != "2" {
		t.Errorf("after a second write usedCount = %s, want 2", got)
	}
}

// fields.usageScan off: field records list declared fields and columns
// without usage, and a noun uses nothing.
func TestFieldUsageScanOff(t *testing.T) {
	a := usageApp(t, `{"fields.usageScan": false}`)
	createTask(t, a.Store, map[string]any{"title": "one", "zzExtra": "x"})
	fields := fieldsByID(t, a)
	if _, ok := fields["task.zzExtra"]; ok {
		t.Error("an undeclared prop is listed with the scan off")
	}
	if title := fields["task.title"]; title.Text("used") != "" || title.Text("declared") != "true" {
		t.Errorf("task.title = %+v, want declared with no usage", title.Fields)
	}
	if uses := relationEnds(t, a.Store, core.Ref{Kind: kindNoun, ID: "task"}, relUses, data.Outgoing); len(uses) != 0 {
		t.Errorf("uses with the scan off: %v", uses)
	}
}

// With no TUI (the CLI, MCP): field records filter by used, data.related
// serves a noun's uses, and the noun's Show page lists them.
func TestFieldUsageHeadless(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	createTask(t, store, map[string]any{"title": "one", "zzExtra": "x"})
	ServeSources(store, t.TempDir())
	tools := mcpui.NewDataTools(store)

	res, err := tools.Query(mcpui.QueryArgs{Kind: kindField, Query: "zzExtra"})
	if err != nil || res.Total == 0 || res.Items[0].Text("used") != "true" {
		t.Fatalf("data.query field task.zzExtra = %+v (%v)", res, err)
	}
	rel, err := tools.Related(mcpui.RelatedArgs{Kind: kindNoun, ID: "task", Relation: relUses, Direction: "outgoing"})
	if err != nil || !slices.ContainsFunc(rel.Records, func(r data.Record) bool { return r.ID == "task.zzExtra" }) {
		t.Fatalf("data.related noun:task uses = %+v (%v)", rel, err)
	}
	snap, err := store.LoadShowSnapshot(core.Ref{Kind: kindNoun, ID: "task"})
	if err != nil {
		t.Fatal(err)
	}
	for _, sec := range snap.Sections {
		if sec.RelKind == relUses && slices.ContainsFunc(sec.Links, func(l data.ShowLink) bool { return l.Ref.ID == "task.zzExtra" }) {
			return
		}
	}
	t.Error("the Show page of noun:task has no Uses section holding task.zzExtra")
}

// The live app scans field usage at most once per fields.usageScanSeconds:
// a write within the gap keeps the usage there is, and the next ask after it
// scans again.
func TestFieldUsageScanGap(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFileName), []byte(`{"fields.usageScanSeconds": 60}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	clock := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	a, err := New(store, Options{ConfigDir: dir, Live: true, Now: func() time.Time { return clock }})
	if err != nil {
		t.Fatal(err)
	}
	c := &a.ext.fieldUsage
	settled := func() int64 {
		t.Helper()
		for range 500 {
			c.mu.Lock()
			running, rev := c.running, c.rev
			c.mu.Unlock()
			if !running {
				return rev
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("usage scan did not finish")
		return 0
	}
	a.fieldUsageStamp()
	first := settled()
	createTask(t, store, map[string]any{"title": "one"})
	a.fieldUsageStamp()
	if got := settled(); got != first {
		t.Fatalf("scanned again within the gap: rev %d -> %d", first, got)
	}
	clock = clock.Add(61 * time.Second)
	a.fieldUsageStamp()
	if got := settled(); got == first {
		t.Fatal("no scan after the gap")
	}
}
