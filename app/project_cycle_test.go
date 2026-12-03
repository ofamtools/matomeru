package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func TestProjectPortalCyclePanesAndSectionsAnywhereIncludingLiveLeader(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	proj, _, err := store.Create(data.CreateInput{
		Kind: data.KindTask,
		Fields: map[string]any{
			"title":      "Portal Power",
			"defaultDir": "/tmp/portal-power",
		},
	}, User)
	if err != nil {
		t.Fatal(err)
	}
	p1, _, err := store.Create(data.CreateInput{
		Kind: data.KindPane,
		Fields: map[string]any{
			"title":     "pane-alpha",
			"harness":   "claude",
			"runStatus": "running",
			"task":      proj.Ref(),
		},
	}, User)
	if err != nil {
		t.Fatal(err)
	}
	p2, _, err := store.Create(data.CreateInput{
		Kind: data.KindPane,
		Fields: map[string]any{
			"title":     "pane-beta",
			"harness":   "codex",
			"runStatus": "running",
			"task":      proj.Ref(),
		},
	}, User)
	if err != nil {
		t.Fatal(err)
	}
	p3, _, err := store.Create(data.CreateInput{
		Kind: data.KindPane,
		Fields: map[string]any{
			"title":     "pane-gamma",
			"harness":   "zsh",
			"runStatus": "running",
			"task":      proj.Ref(),
		},
	}, User)
	if err != nil {
		t.Fatal(err)
	}

	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	d := NewDriver(a, 120, 36)

	// Open the Project Portal tab.
	d.Send(core.CommandEvent{Command: core.Command{
		ID:    CmdProjectTabOpen,
		Args:  map[string]any{"project": proj.ID},
		Actor: User,
	}})
	tabID := projectTabID(proj.ID)
	if a.Space() != tabID {
		t.Fatalf("space = %q, want %q", a.Space(), tabID)
	}

	// Switch to Tasks section (NOT Panes!) and verify ` cycles panes from anywhere in the portal.
	d.Send(core.CommandEvent{Command: core.Command{
		ID:    CmdProjectSectionSelect,
		Args:  map[string]any{"section": "tasks"},
		Actor: User,
	}})
	d.Keys("`")
	firstPane := a.activeChildPaneID(a.State())
	if firstPane == "" || a.Mode() != ModeNormal {
		t.Fatalf("` from Tasks did not open project pane in ModeNormal: pane=%q mode=%q status=%q", firstPane, a.Mode(), a.Status())
	}
	if !strings.Contains(a.Status(), "panes in nav order 1/3:") {
		t.Fatalf("unexpected status after first `: %q", a.Status())
	}

	// Repeated ` cycles to the second pane, and ~ cycles back to the first.
	d.Keys("`")
	secondPane := a.activeChildPaneID(a.State())
	if secondPane == "" || secondPane == firstPane {
		t.Fatalf("second ` did not advance pane: first=%q second=%q", firstPane, secondPane)
	}
	if !strings.Contains(a.Status(), "panes in nav order 2/3:") {
		t.Fatalf("unexpected status after second `: %q", a.Status())
	}
	d.Keys("~")
	if got := a.activeChildPaneID(a.State()); got != firstPane {
		t.Fatalf("~ did not cycle back to %q, got %q", firstPane, got)
	}

	// Also works when focused in site.toc inside the embedded pane site!
	d.Keys("h")
	if !strings.HasPrefix(a.Focus(), tocPrefix) {
		t.Fatalf("expected focus in site.toc, got %q", a.Focus())
	}
	d.Keys("`")
	if got := a.activeChildPaneID(a.State()); got != secondPane {
		t.Fatalf("` from site.toc did not cycle to %q, got %q", secondPane, got)
	}

	// Attach live terminal (ModeTerminal) and use ctrl+a ` / ctrl+a ~ via leader fallthrough!
	d.Keys("enter")
	if a.Mode() != ModeTerminal {
		t.Fatalf("expected ModeTerminal after enter on site.screen, got %q", a.Mode())
	}
	d.Keys("ctrl+a", "`")
	thirdPane := a.activeChildPaneID(a.State())
	if a.Mode() != ModeTerminal {
		t.Fatalf("ctrl+a ` must stay in ModeTerminal, got %q", a.Mode())
	}
	if thirdPane == "" || thirdPane == secondPane || thirdPane == firstPane {
		t.Fatalf("ctrl+a ` did not advance to third pane: got %q (first=%q second=%q)", thirdPane, firstPane, secondPane)
	}
	if !strings.Contains(a.Status(), "panes in nav order 3/3:") {
		t.Fatalf("unexpected status after ctrl+a `: %q", a.Status())
	}

	// Wrap-around via ctrl+a ` goes back to firstPane, and ctrl+a ~ goes back to thirdPane.
	d.Keys("ctrl+a", "`")
	if got := a.activeChildPaneID(a.State()); got != firstPane || a.Mode() != ModeTerminal {
		t.Fatalf("wrap ctrl+a ` expected pane=%q ModeTerminal, got pane=%q mode=%q", firstPane, got, a.Mode())
	}
	d.Keys("ctrl+a", "~")
	if got := a.activeChildPaneID(a.State()); got != thirdPane || a.Mode() != ModeTerminal {
		t.Fatalf("ctrl+a ~ expected pane=%q ModeTerminal, got pane=%q mode=%q", thirdPane, got, a.Mode())
	}

	// Section cycling via ctrl+a g ] from inside live terminal detaches cleanly and advances section!
	d.Keys("ctrl+a", "g", "}")
	if a.Mode() != ModeNormal {
		t.Fatalf("ctrl+a g ] from live terminal should return to ModeNormal, got %q", a.Mode())
	}
	afterSec := a.projectCtrl().activeSection(proj.ID)
	if afterSec == "panes" {
		t.Fatalf("ctrl+a g ] did not advance away from panes section")
	}
	d.Keys("g", "{")
	if got := a.projectCtrl().activeSection(proj.ID); got != "panes" {
		t.Fatalf("g [ did not cycle back to panes section, got %q", got)
	}

	_, _, _ = p1, p2, p3
}

// cycleFixture is a project with panes whose prompt times disagree with the
// order the owner wants: alpha (oldest prompt) with a nested pane delta
// (newest prompt), beta, gamma, an archived eps and a snoozed zeta.
type cycleFixture struct {
	t     *testing.T
	a     *App
	d     *Driver
	store *data.Store
	proj  data.Record
	pane  map[string]data.Record
}

func newCycleFixture(t *testing.T) *cycleFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	f := &cycleFixture{t: t, store: store, pane: map[string]data.Record{}}
	f.proj = f.create(data.KindTask, map[string]any{"title": "Cycle Proj", "defaultDir": "/tmp/cycle-proj"})
	now := time.Now().UTC()
	prompted := func(ago time.Duration) string { return now.Add(-ago).Format(data.TimeFormat) }
	for _, p := range []struct {
		name string
		ago  time.Duration
	}{{"alpha", 3 * time.Hour}, {"beta", time.Hour}, {"gamma", 2 * time.Hour}, {"eps", 4 * time.Hour}, {"zeta", 5 * time.Hour}} {
		f.pane[p.name] = f.create(data.KindPane, map[string]any{"title": "pane-" + p.name, "harness": "zsh", "runStatus": "running", "task": f.proj.Ref(), "promptedAt": prompted(p.ago)})
	}
	f.pane["delta"] = f.create(data.KindPane, map[string]any{"title": "pane-delta", "harness": "zsh", "runStatus": "running", "task": f.proj.Ref(), "promptedAt": prompted(0), "parentPane": f.pane["alpha"].Ref()})
	if _, _, err := store.Archive(f.pane["eps"].Ref(), User); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Snooze(f.pane["zeta"].Ref(), now.Add(24*time.Hour), User); err != nil {
		t.Fatal(err)
	}
	a, err := New(store, Options{FS: smokeFS()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	f.a, f.d = a, NewDriver(a, 140, 40)
	return f
}

func (f *cycleFixture) create(kind string, fields map[string]any) data.Record {
	f.t.Helper()
	rec, _, err := f.store.Create(data.CreateInput{Kind: kind, Fields: fields}, User)
	if err != nil {
		f.t.Fatal(err)
	}
	return *rec
}

// list sets the project's cycle list to the named panes, in order.
func (f *cycleFixture) list(names ...string) {
	f.t.Helper()
	if _, _, err := f.store.ClearRelations(f.proj.Ref(), relCycle, User); err != nil {
		f.t.Fatal(err)
	}
	for _, n := range names {
		if _, _, err := f.store.Relate(data.RelateInput{From: f.proj.Ref(), Kind: relCycle, To: f.pane[n].Ref()}, User); err != nil {
			f.t.Fatal(err)
		}
	}
}

// listed is the project's cycle list, by pane name.
func (f *cycleFixture) listed() []string {
	f.t.Helper()
	recs, err := f.store.RelatedRecords(f.proj.Ref(), relCycle, data.Outgoing)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, r := range recs {
		out = append(out, strings.TrimPrefix(r.Text("title"), "pane-"))
	}
	return out
}

func (f *cycleFixture) set(key string, v any) {
	f.a.cfg.userSettings[key] = v
	f.a.reloadSettings()
	f.a.applySettings()
}

func (f *cycleFixture) openPortal() {
	f.d.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectTabOpen, Args: map[string]any{"project": f.proj.ID}, Actor: User}})
}

// shown is the pane the portal shows (or the Panes page selects), by name.
func (f *cycleFixture) shown() string {
	id := f.a.activeChildPaneID(f.a.State())
	if f.a.Space() == SpacePanes {
		id = f.a.selectedRailPaneID()
	}
	for n, p := range f.pane {
		if p.ID == id {
			return n
		}
	}
	return id
}

// walk presses key n times and returns the panes shown after each press.
func (f *cycleFixture) walk(n int, keys ...string) []string {
	var out []string
	for range n {
		f.d.Keys(keys...)
		out = append(out, f.shown())
	}
	return out
}

// navCursorOn reports whether the portal nav's cursor (its last focus) is
// on the pane's row, and that row is drawn.
func (f *cycleFixture) navCursorOn(name string) bool {
	id := projectNavNodePrefix + "panes." + f.pane[name].ID
	root := f.a.View(f.a.State())
	return f.a.nav.lastFocus["project.nav"] == id && root.Find(id) != nil
}

func TestPaneCycleListOrderSkipsNavFollowsAndMembershipKeys(t *testing.T) {
	f := newCycleFixture(t)
	if _, _, err := f.store.ApplyProps(f.pane["alpha"].Ref(), map[string]any{"runStatus": "idle"}, User); err != nil {
		t.Fatal(err)
	}
	f.openPortal()

	// Empty list: the nav's drawn order, nested delta right after its parent
	// alpha (not by prompt time), snoozed zeta and archived eps skipped.
	got := f.walk(4, "`")
	// The nav draws the panes.order tiers first: idle alpha, the oldest
	// prompt, leads with its child delta.
	if got[0] != "alpha" {
		t.Fatalf("nav walk %v: idle alpha must lead (panes.order tiers)", got)
	}
	if i := slices.Index(got, "alpha"); i < 0 || i+1 >= len(got) || got[i+1] != "delta" {
		t.Fatalf("nav walk %v: delta must follow its parent alpha", got)
	}
	if slices.Contains(got, "zeta") || slices.Contains(got, "eps") || !strings.Contains(f.a.Status(), "panes in nav order 4/4") || !strings.Contains(f.a.Status(), "cycle list empty") || !strings.Contains(f.a.Status(), "1 skipped") {
		t.Fatalf("nav walk %v status %q", got, f.a.Status())
	}

	// The owner's list: its order, whatever the prompt times and the tree
	// say; archived eps skipped; wraps; the nav cursor lands on each row.
	f.list("gamma", "eps", "delta", "alpha", "beta")
	f.d.Send(core.CommandEvent{Command: core.Command{ID: CmdProjectPaneCycle, Args: map[string]any{"to": "last"}, Actor: User}})
	if f.shown() != "beta" || !strings.Contains(f.a.Status(), "cycle 4/4") {
		t.Fatalf("to=last: shown %q status %q", f.shown(), f.a.Status())
	}
	want := []string{"gamma", "delta", "alpha", "beta", "gamma"}
	for i, w := range want {
		f.d.Keys("`")
		if f.shown() != w || !f.navCursorOn(w) {
			t.Fatalf("press %d: shown %q (want %q), nav cursor %q, status %q", i+1, f.shown(), w, f.a.nav.lastFocus["project.nav"], f.a.Status())
		}
		// The nav cursor and the current-record mark (◆) sit on one row.
		if cur := navCurrentRows(f.a); len(cur) != 1 || cur[0] != f.a.nav.lastFocus["project.nav"] {
			t.Fatalf("press %d: current rows %v, nav cursor %q: they must be the same row", i+1, cur, f.a.nav.lastFocus["project.nav"])
		}
		if i == 1 {
			if _, _, err := f.store.ApplyProps(f.pane["beta"].Ref(), map[string]any{"promptedAt": time.Now().Add(time.Hour).UTC().Format(data.TimeFormat)}, User); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !strings.Contains(f.a.Status(), "cycle 1/4: pane-gamma") || !strings.Contains(f.a.Status(), "1 skipped") {
		t.Fatalf("status after wrap: %q", f.a.Status())
	}
	if !f.a.projectCtrl().isNavNodeExpanded(f.proj.ID, "panes."+f.pane["alpha"].ID) {
		t.Fatal("cycling to nested delta must open its parent alpha in the nav")
	}
	if got := f.walk(1, "~"); got[0] != "beta" {
		t.Fatalf("~ from gamma = %v, want beta (wrap back)", got)
	}

	// J / K move the shown pane in its list; the next cycle follows.
	f.walk(1, "~") // alpha
	f.d.Keys("J")
	if got := f.listed(); !slices.Equal(got, []string{"gamma", "eps", "delta", "beta", "alpha"}) {
		t.Fatalf("J on alpha: list %v, status %q", got, f.a.Status())
	}
	if got := f.walk(1, "`"); got[0] != "gamma" {
		t.Fatalf("after J, ` from alpha (now last) = %v, want gamma", got)
	}
	f.d.Keys("K")
	if got := f.listed(); !slices.Equal(got, []string{"gamma", "eps", "delta", "beta", "alpha"}) {
		t.Fatalf("K on the first pane must leave the list: %v", got)
	}

	// pane.cycle.remove takes the shown pane out; p pins it and adds it back
	// last; p again unpins it and leaves it in the list.
	f.d.Send(core.CommandEvent{Command: core.Command{ID: "pane.cycle.remove", Actor: User}})
	if got := f.listed(); slices.Contains(got, "gamma") || !strings.Contains(f.a.Status(), "removed pane-gamma") {
		t.Fatalf("pane.cycle.remove on gamma: list %v status %q", got, f.a.Status())
	}
	f.d.Keys("p")
	if got := f.listed(); len(got) == 0 || got[len(got)-1] != "gamma" {
		t.Fatalf("p must pin gamma and add it last: %v (status %q)", got, f.a.Status())
	}
	f.d.Keys("p")
	if rec, _ := f.store.Get(f.pane["gamma"].Ref()); rec.Bool("pinned") || !slices.Contains(f.listed(), "gamma") {
		t.Fatalf("p again must unpin gamma and keep it listed: pinned %v list %v", rec.Bool("pinned"), f.listed())
	}

	// project.cycle.clear empties it in one change, and u restores it.
	f.d.Send(core.CommandEvent{Command: core.Command{ID: "project.cycle.clear", Actor: User}})
	if got := f.listed(); len(got) != 0 {
		t.Fatalf("project.cycle.clear left %v (status %q)", got, f.a.Status())
	}
	f.d.Keys("u")
	if got := f.listed(); len(got) != 5 {
		t.Fatalf("u after clear: list %v, want all 5 back", got)
	}

	// % opens the project's Show page on its Cycle list section.
	f.d.Keys("%")
	if !strings.HasPrefix(f.a.Focus(), "show.sec.rel.cycle.out") {
		t.Fatalf("%% focus %q space %q status %q", f.a.Focus(), f.a.Space(), f.a.Status())
	}
}

func TestPaneCycleFromPanesPageAndLiveLeader(t *testing.T) {
	f := newCycleFixture(t)
	f.list("gamma", "alpha", "beta")
	f.d.Send(core.CommandEvent{Command: core.Command{ID: CmdRouteOpen, Args: map[string]any{"ref": data.RefText(f.pane["alpha"].Ref()), "route": "screen"}, Actor: User}})
	if f.a.Space() != SpacePanes || f.shown() != "alpha" {
		t.Fatalf("setup: space %q shown %q", f.a.Space(), f.shown())
	}
	if got := f.walk(2, "`"); !slices.Equal(got, []string{"beta", "gamma"}) || f.a.Space() != SpacePanes {
		t.Fatalf("` on the Panes page = %v (space %q, status %q)", got, f.a.Space(), f.a.Status())
	}
	f.d.Send(core.CommandEvent{Command: core.Command{ID: CmdRouteOpen, Args: map[string]any{"ref": data.RefText(f.pane["gamma"].Ref()), "route": "live"}, Actor: User}})
	if f.a.Mode() != ModeTerminal {
		t.Fatalf("setup: live mode %q", f.a.Mode())
	}
	if got := f.walk(1, "ctrl+a", "`"); got[0] != "alpha" || f.a.Mode() != ModeTerminal {
		t.Fatalf("ctrl+a ` from live gamma = %v mode %q status %q", got, f.a.Mode(), f.a.Status())
	}
	f.d.Keys("ctrl+a", "K")
	if got := f.listed(); !slices.Equal(got, []string{"alpha", "gamma", "beta"}) || f.a.Mode() != ModeTerminal {
		t.Fatalf("ctrl+a K from live alpha: list %v mode %q status %q", got, f.a.Mode(), f.a.Status())
	}
}

// With no project here (a pane that belongs to none), ` walks every pane the
// rail lists, in rail order, and says so.
func TestPaneCycleOutsideAnyProjectWalksTheRail(t *testing.T) {
	f := newCycleFixture(t)
	loose := f.create(data.KindPane, map[string]any{"title": "pane-loose", "harness": "zsh", "runStatus": "running", "promptedAt": time.Now().UTC().Format(data.TimeFormat)})
	f.pane["loose"] = loose
	f.d.Send(core.CommandEvent{Command: core.Command{ID: CmdRouteOpen, Args: map[string]any{"ref": data.RefText(loose.Ref()), "route": "screen"}, Actor: User}})
	got := f.walk(1, "`")
	if got[0] == "loose" || f.a.Space() != SpacePanes || !strings.Contains(f.a.Status(), "panes in rail order") || !strings.Contains(f.a.Status(), "no project here") {
		t.Fatalf("` from a pane with no project = %v, status %q", got, f.a.Status())
	}
	// panes.cycle.skipOutsideProject: the default steps over snoozed zeta;
	// an empty list walks it too.
	if !strings.Contains(f.a.Status(), "1 skipped") {
		t.Fatalf("default %s: status %q", SetPanesCycleSkipOutsideProject, f.a.Status())
	}
	f.set(SetPanesCycleSkipOutsideProject, []any{})
	f.d.Send(core.CommandEvent{Command: core.Command{ID: CmdRouteOpen, Args: map[string]any{"ref": data.RefText(loose.Ref()), "route": "screen"}, Actor: User}})
	f.d.Keys("`")
	if strings.Contains(f.a.Status(), "skipped") || !strings.Contains(f.a.Status(), "/6:") {
		t.Fatalf("empty %s: status %q", SetPanesCycleSkipOutsideProject, f.a.Status())
	}
}

func TestPaneCycleSettings(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		value any
		check func(f *cycleFixture) string
	}{
		{"wrap off stops at the end", SetPanesCycleWrap, false, func(f *cycleFixture) string {
			f.walk(3, "`")
			if got := f.walk(1, "`"); got[0] != "beta" || !strings.Contains(f.a.Status(), "panes.cycle.wrap is off") {
				return "past the end: " + got[0] + " · " + f.a.Status()
			}
			return ""
		}},
		{"wrap on wraps", SetPanesCycleWrap, true, func(f *cycleFixture) string {
			if got := f.walk(4, "`"); got[3] != "gamma" {
				return "4th press: " + got[3]
			}
			return ""
		}},
		{"navFollows off keeps the section header", SetProjectsPaneCycleNavFollow, false, func(f *cycleFixture) string {
			f.walk(1, "`")
			if got := f.a.nav.lastFocus["project.nav"]; got != projectNavPrefix+"panes" {
				return "nav cursor " + got
			}
			return ""
		}},
		{"navFollows on lands on the row", SetProjectsPaneCycleNavFollow, true, func(f *cycleFixture) string {
			f.walk(1, "`")
			if !f.navCursorOn("gamma") {
				return "nav cursor " + f.a.nav.lastFocus["project.nav"]
			}
			return ""
		}},
		{"source nav ignores the list", SetPanesCycleSource, "nav", func(f *cycleFixture) string {
			f.walk(1, "`")
			if s := f.a.Status(); !strings.Contains(s, "panes in nav order") || strings.Contains(s, "cycle list empty") {
				return s
			}
			return ""
		}},
		{"source list walks the list", SetPanesCycleSource, "list", func(f *cycleFixture) string {
			if got := f.walk(1, "`"); got[0] != "gamma" || !strings.Contains(f.a.Status(), "cycle 1/3") {
				return got[0] + " · " + f.a.Status()
			}
			return ""
		}},
		{"source pinned walks pinned panes", SetPanesCycleSource, "pinned", func(f *cycleFixture) string {
			if _, _, err := f.store.ApplyProps(f.pane["beta"].Ref(), map[string]any{"pinned": true, "pinnedAt": time.Now().UTC().Format(data.TimeFormat)}, User); err != nil {
				return err.Error()
			}
			if got := f.walk(1, "`"); got[0] != "beta" || !strings.Contains(f.a.Status(), "pinned panes 1/1") {
				return got[0] + " · " + f.a.Status()
			}
			return ""
		}},
		{"skip nothing walks the archived member", SetPanesCycleSkip, []any{}, func(f *cycleFixture) string {
			f.list("gamma", "eps", "beta")
			if got := f.walk(2, "`"); got[1] != "eps" || !strings.Contains(f.a.Status(), "cycle 2/3") {
				return strings.Join(got, ",") + " · " + f.a.Status()
			}
			return ""
		}},
		{"skip archived steps over it", SetPanesCycleSkip, []any{"archived", "snoozed"}, func(f *cycleFixture) string {
			f.list("gamma", "eps", "beta")
			if got := f.walk(2, "`"); got[1] != "beta" || !strings.Contains(f.a.Status(), "1 skipped") {
				return strings.Join(got, ",") + " · " + f.a.Status()
			}
			return ""
		}},
		{"addOnPin off: p only pins", SetPanesCycleAddOnPin, false, func(f *cycleFixture) string {
			f.list()
			f.walk(1, "`")
			f.d.Keys("p")
			if rec, _ := f.store.Get(f.pane[f.shown()].Ref()); !rec.Bool("pinned") || len(f.listed()) != 0 {
				return "pinned " + f.shown() + ", list " + strings.Join(f.listed(), ",") + " · " + f.a.Status()
			}
			return ""
		}},
		{"addOnPin on: p pins and adds", SetPanesCycleAddOnPin, true, func(f *cycleFixture) string {
			f.list()
			f.walk(1, "`")
			f.d.Keys("p")
			if got := f.listed(); len(got) != 1 || got[0] != f.shown() {
				return "list " + strings.Join(got, ",") + " · " + f.a.Status()
			}
			return ""
		}},
		{"anywhere off: only in the portal", SetPanesCycleAnywhere, false, func(f *cycleFixture) string {
			f.d.Send(core.CommandEvent{Command: core.Command{ID: CmdRouteOpen, Args: map[string]any{"ref": data.RefText(f.pane["alpha"].Ref()), "route": "screen"}, Actor: User}})
			f.d.Keys("`")
			if f.shown() != "alpha" || !strings.Contains(f.a.Status(), "panes.cycle.anywhere is off") {
				return f.shown() + " · " + f.a.Status()
			}
			return ""
		}},
		{"anywhere on: the Panes page cycles", SetPanesCycleAnywhere, true, func(f *cycleFixture) string {
			f.d.Send(core.CommandEvent{Command: core.Command{ID: CmdRouteOpen, Args: map[string]any{"ref": data.RefText(f.pane["alpha"].Ref()), "route": "screen"}, Actor: User}})
			if got := f.walk(1, "`"); got[0] != "beta" {
				return got[0] + " · " + f.a.Status()
			}
			return ""
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCycleFixture(t)
			f.list("gamma", "alpha", "beta")
			f.set(tc.key, tc.value)
			f.openPortal()
			if msg := tc.check(f); msg != "" {
				t.Fatalf("%s=%v: %s", tc.key, tc.value, msg)
			}
		})
	}
}
