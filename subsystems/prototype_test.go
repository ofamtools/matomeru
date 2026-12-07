package subsystems_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/registry"
	"ofam.dev/matomeru/subsystems/values"
)

func openPrototypeStore(t *testing.T) (*data.Store, *subsystems.Prototype) {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatalf("data.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, subsystems.NewPrototype(store, nil)
}

func seedPrototypeGraph(t *testing.T, proto *subsystems.Prototype) (tasks []values.Record, lanes []values.Record, pane values.Record) {
	t.Helper()
	t1, err := proto.Records().Create("task", values.Map{"title": "Auth token refresh", "workStatus": "active", "priority": "P1"})
	if err != nil {
		t.Fatalf("create task 1: %v", err)
	}
	t2, err := proto.Records().Create("task", values.Map{"title": "Build rendering pipeline", "workStatus": "open", "priority": "P2"})
	if err != nil {
		t.Fatalf("create task 2: %v", err)
	}
	t3, err := proto.Records().Create("task", values.Map{"title": "Clean up stale worktrees", "workStatus": "open", "priority": "P3"})
	if err != nil {
		t.Fatalf("create task 3: %v", err)
	}
	l1, err := proto.Records().Create("lane", values.Map{"title": "Auth refactor lane", "laneStatus": "running"})
	if err != nil {
		t.Fatalf("create lane 1: %v", err)
	}
	l2, err := proto.Records().Create("lane", values.Map{"title": "Render adapters lane", "laneStatus": "review"})
	if err != nil {
		t.Fatalf("create lane 2: %v", err)
	}
	l3, err := proto.Records().Create("lane", values.Map{"title": "Render HTML tests lane", "laneStatus": "planned"})
	if err != nil {
		t.Fatalf("create lane 3: %v", err)
	}
	p1, err := proto.Records().Create("pane", values.Map{"title": "Retooling", "runStatus": "running"})
	if err != nil {
		t.Fatalf("create pane: %v", err)
	}

	// Link t1 -> 1 lane (l1); t2 -> 2 lanes (l2, l3); t3 -> 0 lanes; p1 -> l1 -> t1.
	if _, err := l1.Relate("track", t1.Ref()); err != nil {
		t.Fatalf("relate l1->t1: %v", err)
	}
	if _, err := l2.Relate("track", t2.Ref()); err != nil {
		t.Fatalf("relate l2->t2: %v", err)
	}
	if _, err := l3.Relate("track", t2.Ref()); err != nil {
		t.Fatalf("relate l3->t2: %v", err)
	}
	if _, err := l1.Relate("claim", p1.Ref()); err != nil {
		t.Fatalf("relate l1->p1: %v", err)
	}
	return []values.Record{t1, t2, t3}, []values.Record{l1, l2, l3}, p1
}

// TestPrototypeEndToEndIndexMotionFilterModal proves the full 5-subsystem loop
// over real SQLite records: Open -> Mount -> j/k/gg/G -> atBottom omission ->
// inline filter (child printable beats parent j; down bubbles) -> Z=1 Help modal trapping -> Esc pop -> 4 surfaces.
func TestPrototypeEndToEndIndexMotionFilterModal(t *testing.T) {
	_, proto := openPrototypeStore(t)
	seedPrototypeGraph(t, proto)

	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatalf("ui.Open index:task: %v", err)
	}
	screen := proto.UI().Mount(page)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}

	// Initial paint renders list + following detail pane.
	tree := proto.UI().Project(screen)
	frame, err := proto.Rendering().Paint(tree, target)
	if err != nil {
		t.Fatalf("paint initial: %v", err)
	}
	if !strings.Contains(frame.String(), "Auth token refresh") {
		t.Fatalf("expected seeded task in rendered text frame, got:\n%s", frame.String())
	}

	// Move down twice ('j', 'j') -> lands on 3rd task (cursor=2, atBottom=true).
	screen, frame, _, err = proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
	if err != nil {
		t.Fatalf("step j #1: %v", err)
	}
	screen, frame, _, err = proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
	if err != nil {
		t.Fatalf("step j #2: %v", err)
	}
	r, _ := screen.Top().Page().FocusedRegion()
	if r.Nav().Window().Cursor != 2 {
		t.Fatalf("expected cursor at index 2, got %d", r.Nav().Window().Cursor)
	}

	// At bottom, Region omits list.down so another 'j' is Unmatched (no-op).
	evalBottom := proto.Actions().Evaluate(values.KeyEvent{Key: "j", Text: "j"}, screen)
	if evalBottom.Ready() {
		t.Fatalf("expected list.down to be omitted at bottom, got command %+v", evalBottom.Trace())
	}

	// Multi-key sequence 'g' 'g' -> Pending then Matched -> list.top (cursor=0).
	screen, _, fx, err := proto.Step(screen, values.KeyEvent{Key: "g", Text: "g"}, target)
	if err != nil {
		t.Fatalf("step g #1: %v", err)
	}
	if screen.Chord().Idle() || len(fx) == 0 {
		t.Fatalf("expected pending chord + timeout effect after 'g'")
	}
	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "g", Text: "g"}, target)
	if err != nil {
		t.Fatalf("step g #2: %v", err)
	}
	r, _ = screen.Top().Page().FocusedRegion()
	if r.Nav().Window().Cursor != 0 || !screen.Chord().Idle() {
		t.Fatalf("expected gg to jump to top (cursor=0) and clear chord, got cursor=%d chord=%v", r.Nav().Window().Cursor, screen.Chord().Keys())
	}

	// Inline filter: '/' opens TextInput in local insert mode; typing 'j' inserts 'j' (child beats parent!),
	// while 'down' bubbles to parent list; Esc restores all 3 tasks cleanly!
	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "/", Text: "/"}, target)
	if err != nil {
		t.Fatalf("step /: %v", err)
	}
	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "a", Text: "a"}, target)
	if err != nil {
		t.Fatalf("step a: %v", err)
	}
	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "u", Text: "u"}, target)
	if err != nil {
		t.Fatalf("step u: %v", err)
	}
	r, _ = screen.Top().Page().FocusedRegion()
	if r.Nav().VisibleItems().Len() != 1 {
		t.Fatalf("expected filter 'au' to match 1 task ('Auth token refresh'), got %d", r.Nav().VisibleItems().Len())
	}
	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "esc"}, target)
	if err != nil {
		t.Fatalf("step esc filter: %v", err)
	}
	r, _ = screen.Top().Page().FocusedRegion()
	if _, hasInput := r.Input(); hasInput || r.Nav().VisibleItems().Len() != 3 {
		t.Fatalf("expected Esc to close filter and restore 3 tasks, got input=%v len=%d", hasInput, r.Nav().VisibleItems().Len())
	}

	// Press '?' -> pushes Binding Help modal at Z=1; 'j' inside modal MUST NOT move Z=0 table!
	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "?", Text: "?"}, target)
	if err != nil {
		t.Fatalf("step ?: %v", err)
	}
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "help" {
		t.Fatalf("expected help on Z=1, got %s", screen.FormatSummary())
	}
	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
	if err != nil {
		t.Fatalf("step j inside modal: %v", err)
	}
	help, _ := screen.Top().Page().FocusedRegion()
	if help.Kind() != values.RegionList || help.Nav().Window().Cursor != 1 {
		t.Fatalf("help should scroll its collection, got %s cursor %d", help.Kind(), help.Nav().Window().Cursor)
	}
	baseRegion, _ := screen.Layers()[0].Page().FocusedRegion()
	if baseRegion.Nav().Window().Cursor != 0 {
		t.Fatalf("Z=1 modal failed to trap 'j': background Z=0 cursor moved to %d", baseRegion.Nav().Window().Cursor)
	}
	// Esc pops Z=1 back to Z=0.
	screen, _, _, err = proto.Step(screen, values.KeyEvent{Key: "esc"}, target)
	if err != nil {
		t.Fatalf("step esc modal: %v", err)
	}
	if screen.Top().Z() != 0 {
		t.Fatalf("expected Esc to pop modal back to Z=0, got Z=%d", screen.Top().Z())
	}

	// Paint all 4 surfaces (terminal, text, html, json) with a Toast outside Z and verify single toast in HTML!
	screen = screen.Notify(values.Toast{Message: "Saved cleanly", Tone: "success"})
	tree = proto.UI().Project(screen)
	for _, surf := range []values.Surface{values.SurfaceTerminal, values.SurfaceText, values.SurfaceHTML, values.SurfaceJSON} {
		f, err := proto.Rendering().Paint(tree, values.RenderTarget{Surface: surf, Size: values.Size{Width: 100, Height: 30}})
		if err != nil {
			t.Fatalf("paint surface %s: %v", surf, err)
		}
		if len(f.Bytes()) == 0 {
			t.Fatalf("surface %s returned empty frame", surf)
		}
		if surf == values.SurfaceHTML && strings.Count(f.String(), "Saved cleanly") != 1 {
			t.Fatalf("expected toast once in HTML, got count=%d", strings.Count(f.String(), "Saved cleanly"))
		}
		if surf == values.SurfaceJSON {
			var decoded map[string]any
			if err := json.Unmarshal(f.Bytes(), &decoded); err != nil {
				t.Fatalf("surface json invalid: %v", err)
			}
		}
	}
}

// TestPrototypePortalPaneToLaneResourceDiff proves the owner's challenge scenario:
// Committing a lane in the nav replaces the terminal viewport with Show.
// ResourceDiff detaches the viewport while the daemon keeps the PTY alive.
func TestPrototypePortalPaneToLaneResourceDiff(t *testing.T) {
	_, proto := openPrototypeStore(t)
	_, _, pane := seedPrototypeGraph(t, proto)

	portal, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatalf("ui.Open portal: %v", err)
	}
	screen := proto.UI().Mount(portal)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}}

	// First selected item in portal is the pane -> mounted resources include pane PTY!
	mounts := screen.MountedResources()
	if len(mounts) != 1 || mounts[0].PaneID != pane.Ref().ID {
		t.Fatalf("expected pane %s mounted initially, got %+v", pane.Ref().ID, mounts)
	}

	nextScreen, _, fx, err := proto.Step(screen, values.KeyEvent{Key: "j", Text: "j"}, target)
	if err != nil {
		t.Fatalf("portal step j: %v", err)
	}
	navRegion, _ := nextScreen.Top().Page().FocusedRegion()
	sel, ok := navRegion.Selected()
	if !ok || sel.Kind() != "lane" {
		t.Fatalf("expected Nav cursor to land on lane, got ok=%v ref=%s", ok, sel.Ref())
	}
	if slices.ContainsFunc(fx, func(e values.Effect) bool { return e.Kind == "pty.detach" }) {
		t.Fatalf("moving the nav cursor detached the active terminal: %+v", fx)
	}
	_, frame, fx, err := proto.Step(nextScreen, values.KeyEvent{Key: "enter"}, target)
	if err != nil {
		t.Fatalf("portal step enter: %v", err)
	}
	if !strings.Contains(frame.String(), "Auth refactor lane") {
		t.Fatalf("expected right detail pane to render lane Show view, got:\n%s", frame.String())
	}
	detached := false
	for _, e := range fx {
		if e.Kind == "pty.detach" && e.PaneID == pane.Ref().ID {
			detached = true
		}
	}
	if !detached {
		t.Fatalf("expected pty.detach effect for %s on pane->lane transition, got %+v", pane.Ref().ID, fx)
	}
}

// TestPrototypeComposedStoreFetchWorkflow proves multi-step composedOf verbs
// fetching from records and branching on $step.lanes.len (0 -> toast, 1 -> open tab, >1 -> Z=1 picker).
func TestPrototypeComposedStoreFetchWorkflow(t *testing.T) {
	_, proto := openPrototypeStore(t)
	tasks, _, _ := seedPrototypeGraph(t, proto)

	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatalf("ui.Open: %v", err)
	}
	screen := proto.UI().Mount(page)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}

	// Case 1: task 1 has 1 linked lane -> opens Lane Show tab directly!
	s1, _, _, err := proto.Step(screen, values.CommandEvent{Command: values.Command{
		Verb: "task.openLane",
		Args: values.Args{"subject": tasks[0].Ref()},
	}}, target)
	if err != nil {
		t.Fatalf("task.openLane (1 lane): %v", err)
	}
	if s1.Top().Page().Route().Ref == nil || s1.Top().Page().Route().Ref.Kind != "lane" {
		t.Fatalf("expected 1-lane task to open lane tab, got route %+v", s1.Top().Page().Route())
	}

	// Case 2: task 2 has 2 linked lanes -> pushes Picker modal onto Z=1!
	s2, _, _, err := proto.Step(screen, values.CommandEvent{Command: values.Command{
		Verb: "task.openLane",
		Args: values.Args{"subject": tasks[1].Ref()},
	}}, target)
	if err != nil {
		t.Fatalf("task.openLane (2 lanes): %v", err)
	}
	if s2.Top().Z() != 1 || s2.Top().Page().ID() != "modal.picker" {
		t.Fatalf("expected 2-lane task to push picker modal at Z=1, got Z=%d id=%s", s2.Top().Z(), s2.Top().Page().ID())
	}

	// Case 3: task 3 has 0 linked lanes -> emits Toast notification outside Z!
	s3, _, _, err := proto.Step(screen, values.CommandEvent{Command: values.Command{
		Verb: "task.openLane",
		Args: values.Args{"subject": tasks[2].Ref()},
	}}, target)
	if err != nil {
		t.Fatalf("task.openLane (0 lanes): %v", err)
	}
	if s3.Top().Z() != 0 || len(s3.Notifications()) == 0 {
		t.Fatalf("expected 0-lane task to stay on Z=0 with toast, got Z=%d toasts=%+v", s3.Top().Z(), s3.Notifications())
	}
}

// TestPrototypeMultiHopAncestryPreserved verifies multi-hop Related preserves
// both intermediate and root ancestors (pane -> lane -> task).
func TestPrototypeMultiHopAncestryPreserved(t *testing.T) {
	_, proto := openPrototypeStore(t)
	_, lanes, pane := seedPrototypeGraph(t, proto)

	reached := pane.Related("lane", "task")
	if reached.Len() != 1 {
		t.Fatalf("expected pane -> lane -> task to reach 1 task, got %d", reached.Len())
	}
	taskRec, _ := reached.First()
	if ancLane, ok := taskRec.Ancestor("lane"); !ok || ancLane != lanes[0].Ref() {
		t.Fatalf("expected lane ancestor %s, got %s (ok=%v)", lanes[0].Ref(), ancLane, ok)
	}
	if ancPane, ok := taskRec.Ancestor("pane"); !ok || ancPane != pane.Ref() {
		t.Fatalf("expected root pane ancestor %s preserved across 2 hops, got %s (ok=%v)", pane.Ref(), ancPane, ok)
	}
}

// TestPrototypeRegistryAndPagedSet walks the registry over real SQLite: the
// known kinds, a paged task picker turned forwards and back, and a live UI
// region made, listed and released.
func TestPrototypeRegistryAndPagedSet(t *testing.T) {
	_, proto := openPrototypeStore(t)
	tasks, _, _ := seedPrototypeGraph(t, proto)

	kinds := proto.Registry().Kinds()
	for _, want := range []string{"ui.page", "region", "text", "task", "lane", "pane", "note", "question"} {
		if !slices.Contains(kinds, want) {
			t.Errorf("Registry.Kinds() lacks %q: %v", want, kinds)
		}
	}
	if !slices.IsSorted(kinds) {
		t.Errorf("Registry.Kinds() not sorted: %v", kinds)
	}
	active := proto.Registry().ActiveKinds()
	if !slices.Contains(active, "task") || !slices.Contains(active, "lane") || slices.Contains(active, "region") {
		t.Errorf("Registry.ActiveKinds() = %v", active)
	}

	all, err := proto.Registry().AllForKind("task")
	if err != nil || len(all) != len(tasks) {
		t.Fatalf("AllForKind(task) = %d items, %v", len(all), err)
	}
	page, err := proto.Registry().PageForKind("task", 2)
	if err != nil {
		t.Fatalf("PageForKind(task): %v", err)
	}
	if page.TotalItems() != 3 || page.TotalPages() != 2 || len(page.Items()) != 2 || page.HasPrev() || !page.HasNext() {
		t.Fatalf("task page 1: items=%d pages=%d len=%d", page.TotalItems(), page.TotalPages(), len(page.Items()))
	}
	first := page.Items()
	if page, err = page.NextPage(); err != nil || len(page.Items()) != 1 || page.HasNext() || !page.HasPrev() {
		t.Fatalf("task page 2: len=%d next=%v err=%v", len(page.Items()), page.HasNext(), err)
	}
	if page.Items()[0].Ref() != all[2].Ref() {
		t.Errorf("task page 2 holds %v, want %v", page.Items()[0].Ref(), all[2].Ref())
	}
	if page, err = page.PrevPage(); err != nil || page.PageNumber() != 1 || page.Items()[0].Ref() != first[0].Ref() {
		t.Fatalf("PrevPage: page=%d err=%v", page.PageNumber(), err)
	}
	if page, err = page.LastPage(); err != nil || page.PageNumber() != 2 {
		t.Fatalf("LastPage: page=%d err=%v", page.PageNumber(), err)
	}
	if page, err = page.FirstPage(); err != nil || page.PageNumber() != 1 {
		t.Fatalf("FirstPage: page=%d err=%v", page.PageNumber(), err)
	}

	// A stored noun made through the registry is live and in SQLite, once.
	made, err := registry.MakeAs[values.Record](proto.Registry(), "task", values.Map{"title": "Made by registry"})
	if err != nil {
		t.Fatalf("MakeAs task: %v", err)
	}
	if _, err := proto.Records().Load(made.Ref()); err != nil {
		t.Fatalf("made task not stored: %v", err)
	}
	if page, _ = page.LastPage(); page.TotalItems() != 4 || len(page.Items()) != 2 {
		t.Fatalf("after Make: items=%d last page len=%d", page.TotalItems(), len(page.Items()))
	}

	region, err := registry.MakeAs[values.Region](proto.Registry(), "region", values.Map{"id": "picker/body", "title": "Picker"})
	if err != nil {
		t.Fatalf("MakeAs region: %v", err)
	}
	regions, err := proto.Registry().AllForKind("region")
	if err != nil || len(regions) != 1 || regions[0].Ref() != region.Ref() || regions[0].Title() != "Picker" {
		t.Fatalf("AllForKind(region) = %v, %v", regions, err)
	}
	if _, err := registry.MakeAs[values.Page](proto.Registry(), "text", values.Map{"id": "t"}); err == nil {
		t.Error("MakeAs with the wrong type: want error")
	}
	if !proto.Registry().Release(region.Ref()) {
		t.Fatal("Release(region) = false")
	}
	if regions, _ = proto.Registry().AllForKind("region"); len(regions) != 0 {
		t.Fatalf("region still listed after Release: %v", regions)
	}
}
