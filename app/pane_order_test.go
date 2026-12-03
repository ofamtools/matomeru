package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// paneOrderFixture is one project with panes in every tier panes.order
// names by default and outside them, prompted so that prompt order and tier
// order differ, plus a needs-you child under a running parent.
type paneOrderFixture struct {
	t     *testing.T
	store *data.Store
	a     *App
	d     *Driver
	proj  data.Record
	pane  map[string]data.Record
}

func newPaneOrderFixture(t *testing.T) *paneOrderFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	f := &paneOrderFixture{t: t, store: store, pane: map[string]data.Record{}}
	proj, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Order Proj", "defaultDir": "/tmp/order-proj"}}, User)
	if err != nil {
		t.Fatal(err)
	}
	f.proj = *proj
	now := time.Now().UTC()
	mk := func(name, state string, ago time.Duration, extra map[string]any) {
		fields := map[string]any{"title": "pane-" + name, "harness": "zsh", "runStatus": state, "task": f.proj.Ref(), "promptedAt": now.Add(-ago).Format(data.TimeFormat)}
		for k, v := range extra {
			fields[k] = v
		}
		rec, _, err := store.Create(data.CreateInput{Kind: data.KindPane, Fields: fields}, User)
		if err != nil {
			t.Fatal(err)
		}
		f.pane[name] = *rec
	}
	mk("run", "running", 1*time.Minute, nil)
	mk("exited", "exited", 2*time.Minute, nil)
	mk("done", "done", 3*time.Minute, nil)
	mk("idle", "idle", 4*time.Minute, nil)
	mk("need", "needs_you", 5*time.Minute, nil)
	mk("star", "running", 6*time.Minute, nil)
	mk("both", "idle", 7*time.Minute, nil)
	mk("pin", "done", 8*time.Minute, map[string]any{"pinned": true})
	mk("idle2", "idle", 9*time.Minute, nil)
	mk("parent", "running", 10*time.Minute, nil)
	mk("child", "needs_you", 0, map[string]any{"parentPane": f.pane["parent"].Ref()})
	for _, n := range []string{"star", "both"} {
		if _, _, err := store.Star(f.pane[n].Ref(), User); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Pin(f.pane["both"].Ref(), User); err != nil {
		t.Fatal(err)
	}
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	f.a, f.d = a, NewDriver(a, 160, 50)
	f.d.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectTabOpen, Args: map[string]any{"project": f.proj.ID}, Actor: User}})
	pc := a.projectCtrl()
	pc.setNavSectionExpanded(f.proj.ID, "panes", true)
	pc.setNavNodeExpanded(f.proj.ID, "panes."+f.pane["parent"].ID, true)
	return f
}

func (f *paneOrderFixture) name(id string) string {
	for n, p := range f.pane {
		if p.ID == id {
			return n
		}
	}
	return id
}

// rail is the rail's rows in the project's group, by name.
func (f *paneOrderFixture) rail() []string {
	var out []string
	for _, it := range f.a.rail().Items() {
		if !it.Header && it.Group == "Order Proj" {
			out = append(out, f.name(it.Row.Ref.ID))
		}
	}
	return out
}

// nav is the portal nav's Panes section rows in drawing order, by name.
func (f *paneOrderFixture) nav() []string {
	var out []string
	prefix := projectNavNodePrefix + "panes."
	for _, id := range collectNavRowIDs(f.a.View(f.a.State())) {
		if strings.HasPrefix(id, prefix) {
			out = append(out, f.name(strings.TrimPrefix(id, prefix)))
		}
	}
	return out
}

// body is the portal's Panes section tree rows in drawing order, by name.
func (f *paneOrderFixture) body() []string {
	f.d.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectSectionSelect, Args: map[string]any{"section": "panes"}, Actor: User}})
	f.a.View(f.a.State())
	var out []string
	for _, row := range f.a.projectCtrl().trees[projectPanesTree].Flatten() {
		if row.Node.Ref != nil {
			out = append(out, f.name(row.Node.Ref.ID))
		}
	}
	return out
}

func TestPanesOrderTiersAcrossRailNavAndSectionBody(t *testing.T) {
	f := newPaneOrderFixture(t)

	// Pinned (both, pin), starred, needs you (need; parent rises with its
	// needs-you child), idle, done, then the rest; each tier keeps the
	// prompt order. The rail is flat, so the child sits in its own tier.
	wantTree := []string{"both", "pin", "star", "need", "parent", "child", "idle", "idle2", "done", "run", "exited"}
	wantRail := []string{"both", "pin", "star", "child", "need", "parent", "idle", "idle2", "done", "run", "exited"}
	if got := f.rail(); !slices.Equal(got, wantRail) {
		t.Fatalf("rail = %v, want %v", got, wantRail)
	}
	if got := f.nav(); !slices.Equal(got, wantTree) {
		t.Fatalf("nav = %v, want %v", got, wantTree)
	}
	if got := f.body(); !slices.Equal(got, wantTree) {
		t.Fatalf("section body = %v, want %v", got, wantTree)
	}

	// A pane an agent moves from running to needs you rises to its tier; the
	// cursor on it in the rail and the nav stays on its record.
	if !selectRow(f.a.rail(), data.RefText(f.pane["run"].Ref())) {
		t.Fatal("the rail has no run row")
	}
	navID := projectNavNodePrefix + "panes." + f.pane["run"].ID
	f.a.Shell.State = withFocus(f.a.State(), navID)
	if _, _, err := f.store.ApplyProps(f.pane["run"].Ref(), map[string]any{"runStatus": "needs_you"}, User); err != nil {
		t.Fatal(err)
	}
	// The rail is newest prompt first: run, the newest root, leads its tier
	// after the child. The nav's panes keep the rail's order within a tier.
	if got := f.rail(); !slices.Equal(got[:7], []string{"both", "pin", "star", "child", "run", "need", "parent"}) {
		t.Fatalf("rail after run needs you = %v: run must join the needs-you tier", got)
	}
	if row, ok := f.a.rail().Focused(); !ok || row.Row.Ref.ID != f.pane["run"].ID {
		t.Fatalf("rail cursor left run: %+v", row)
	}
	wantTree = []string{"both", "pin", "star", "run", "need", "parent", "child", "idle", "idle2", "done", "exited"}
	if got := f.nav(); !slices.Equal(got, wantTree) {
		t.Fatalf("nav after run needs you = %v, want %v", got, wantTree)
	}
	if got := f.a.Focus(); got != navID {
		t.Fatalf("nav cursor %q, want it on run %q", got, navID)
	}
}

func TestPanesOrderEmptyKeepsEachListsOwnOrder(t *testing.T) {
	f := newPaneOrderFixture(t)
	setSettingForTest(t, f.a, SetPanesOrder, []any{})

	// Today's order: the rail newest prompt first; the nav and the section
	// body the same, the child under its parent.
	wantRail := []string{"child", "run", "exited", "done", "idle", "need", "star", "both", "pin", "idle2", "parent"}
	wantTree := []string{"run", "exited", "done", "idle", "need", "star", "both", "pin", "idle2", "parent", "child"}
	if got := f.rail(); !slices.Equal(got, wantRail) {
		t.Fatalf("rail = %v, want %v", got, wantRail)
	}
	if got := f.nav(); !slices.Equal(got, wantTree) {
		t.Fatalf("nav = %v, want %v", got, wantTree)
	}
	if got := f.body(); !slices.Equal(got, wantTree) {
		t.Fatalf("section body = %v, want %v", got, wantTree)
	}
}
