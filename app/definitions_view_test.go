package app

import (
	"os"
	"path/filepath"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// viewApp is a definitionApp drawn on a task index holding one task.
func viewApp(t *testing.T) (*App, core.Ref) {
	t.Helper()
	a, _ := definitionApp(t)
	rec, _, err := a.Store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "drawn task"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	d := NewDriver(a, 120, 40)
	d.Send(core.CommandEvent{Command: core.Command{ID: "route.open", Args: map[string]any{"kind": data.KindTask}, Actor: User}})
	d.Keys("j")
	return a, rec.Ref()
}

// relationTo reports whether rels holds from -kind-> to.
func relationTo(rels []data.Relation, from core.Ref, kind string, to core.Ref) bool {
	for _, r := range rels {
		if r.From == from && r.Kind == kind && r.To == to {
			return true
		}
	}
	return false
}

// The node noun lists every drawn node and every item inside a list, with
// the record each stands for, its component, its rect and its traits.
func TestNodeSourceListsDrawnNodesAndItems(t *testing.T) {
	a, task := viewApp(t)
	recs := listDefinitions(t, a, kindNode)
	if len(recs) == 0 {
		t.Fatal("no node records for a drawn screen")
	}
	src := a.ext.recordSources[definitionSourcePrefix+viewSourceName].(*definitionSource)
	var item, focused, withRect, withComponent, withTrait bool
	for _, rec := range recs {
		ref := rec.Ref()
		rels := src.Relations(ref)
		item = item || (rec.Fields["kind"] == itemKind && relationTo(rels, ref, relShows, task))
		focused = focused || rec.Fields["focused"] == true
		_, hasRect := rec.Fields["rect"].(map[string]any)
		withRect = withRect || hasRect
		for _, r := range rels {
			withComponent = withComponent || (r.From == ref && r.Kind == relIsA && r.To.Kind == kindComponent)
			withTrait = withTrait || (r.From == ref && r.Kind == relHas && r.To.Kind == kindTrait)
		}
	}
	if !item || !focused || !withRect || !withComponent || !withTrait {
		t.Fatalf("item showing the task %v, focused %v, rect %v, component %v, trait %v", item, focused, withRect, withComponent, withTrait)
	}
}

// node.exportLive on: the live TUI writes its tree and a process that draws
// nothing serves it; off: nothing is exported.
func TestViewExportSetting(t *testing.T) {
	a, _ := viewApp(t)
	dir := t.TempDir()
	a.opts.DataDir, a.opts.Live = dir, true
	setAppSetting(a, SetNodeExportLive, false)
	if a.viewExportDue() {
		t.Fatal("node.exportLive off still exports")
	}
	setAppSetting(a, SetNodeExportLive, true)
	if !a.viewExportDue() {
		t.Fatal("node.exportLive on does not export")
	}
	file, err := a.writeViewExport()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil || filepath.Dir(filepath.Dir(file)) != dir {
		t.Fatalf("export file %s: %v", file, err)
	}
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	reader, err := New(store, Options{ConfigDir: t.TempDir(), DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(listDefinitions(t, reader, kindNode)), len(listDefinitions(t, a, kindNode)); got == 0 || got != want {
		t.Fatalf("headless reader serves %d nodes, the TUI %d", got, want)
	}
}
