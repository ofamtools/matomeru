package subsystems_test

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/values"
)

func TestPortalV2NavWidth(t *testing.T) {
	_, proto := openPrototypeStore(t)
	createPortalRecord(t, proto, "pane", values.Map{"title": "shell", "runStatus": "running"})
	index := values.Route{View: "index", Params: values.Map{"kind": "pane"}}

	wantSplit := func(route values.Route, want float64) {
		t.Helper()
		page, err := proto.UI().Open(route)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range proto.UI().Project(proto.UI().Mount(page)).Nodes() {
			if node.ID == "z0/regions" && node.Kind == "split" {
				if math.Abs(node.Ratio-want) > 1e-9 {
					t.Fatalf("%s split ratio = %g, want %g", route.View, node.Ratio, want)
				}
				return
			}
		}
		t.Fatalf("%s does not project a two-region split", route.View)
	}
	wantSplit(values.Route{View: "portal"}, .22)
	wantSplit(index, .55)

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "portal.navWidth"})
	mustSet(t, setting, "value", 31)
	wantSplit(values.Route{View: "portal"}, .31)
	wantSplit(index, .55)
	indexSetting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "index.listWidth"})
	mustSet(t, indexSetting, "value", 63)
	wantSplit(index, .63)
	wantSplit(values.Route{View: "portal"}, .31)
}

func TestPortalV2PaneScopeAndInnerTabs(t *testing.T) {
	_, proto := openPrototypeStore(t)
	first := seedPortalPane(t, proto, "alpha")
	second := seedPortalPane(t, proto, "日本語")
	h := mountPortalV2(t, proto)
	h.wantInnerTabs(1, first.pane.Title(), first.pane.Ref())
	h.wantScope(first, second)
	h.wantCurrentPane(first.pane.Title())

	h.selectNavRef(second.pane.Ref())
	h.wantScope(first, second)
	h.wantInnerTabs(1, first.pane.Title(), first.pane.Ref())
	effects := h.key("enter")
	h.wantInnerTabs(2, second.pane.Title(), second.pane.Ref())
	h.wantPaneTabStrip("["+first.pane.Title()+"]", "["+second.pane.Title()+" *]")
	h.wantScope(second, first)
	h.wantCurrentPane(second.pane.Title())
	wantPortalPTY(t, effects, "pty.detach", first.pane.Ref())
	wantPortalPTY(t, effects, "pty.attach", second.pane.Ref())

	effects = h.key("alt+h")
	h.wantInnerTabs(2, first.pane.Title(), first.pane.Ref())
	h.wantPaneTabStrip("["+first.pane.Title()+" *]", "["+second.pane.Title()+"]")
	h.wantScope(first, second)
	h.wantCurrentPane(first.pane.Title())
	wantPortalPTY(t, effects, "pty.detach", second.pane.Ref())
	wantPortalPTY(t, effects, "pty.attach", first.pane.Ref())
	h.key("alt+l")
	h.wantInnerTabs(2, second.pane.Title(), second.pane.Ref())
	h.wantScope(second, first)

	h.focusNav()
	h.selectNavRef(second.pane.Ref())
	h.key("enter")
	h.wantInnerTabs(2, second.pane.Title(), second.pane.Ref())
	h.key("alt+h")

	for i, item := range []values.Record{first.lane, first.question, first.document} {
		h.focusNav()
		h.selectNavRef(item.Ref())
		effects = h.key("enter")
		h.wantInnerTabs(i+3, item.Title(), item.Ref())
		if got := h.screen.Top().Page().WorkspaceScope(); got != first.pane.Ref() {
			t.Fatalf("opening %s changed Portal scope to %s", item.Ref(), got)
		}
		if i == 0 {
			wantPortalPTY(t, effects, "pty.detach", first.pane.Ref())
		}
		if mounts := h.screen.MountedResources(); len(mounts) != 0 {
			t.Fatalf("%s mounted a PTY: %+v", item.Ref(), mounts)
		}
	}
	h.focusNav()
	h.selectNavRef(first.document.Ref())
	h.key("enter")
	h.wantInnerTabs(5, first.document.Title(), first.document.Ref())

	effects = h.key("alt+l")
	h.wantInnerTabs(5, first.pane.Title(), first.pane.Ref())
	wantPortalPTY(t, effects, "pty.attach", first.pane.Ref())
	effects = h.key("alt+h")
	h.wantInnerTabs(5, first.document.Title(), first.document.Ref())
	wantPortalPTY(t, effects, "pty.detach", first.pane.Ref())
	h.key("ctrl+w")
	h.wantTabClosed(first.document.Ref(), 4)
}

func TestPortalV2ContextPagingFilterAndPins(t *testing.T) {
	_, proto := openPrototypeStore(t)
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "context shell", "runStatus": "running"})
	project := createPortalRecord(t, proto, "task", values.Map{"title": "context project"})
	task := createPortalRecord(t, proto, "task", values.Map{"title": "context task", "parent": project.Ref()})
	pane = mustSet(t, pane, "task", task.Ref())
	foreignTask := createPortalRecord(t, proto, "task", values.Map{"title": "other task"})
	foreign := createPortalRecord(t, proto, "context", values.Map{
		"title": "outside scope", "task": foreignTask.Ref(), "contextKind": "file", "pinStatus": "pinned",
	})
	projectPin := createPortalRecord(t, proto, "context", values.Map{
		"title": "project-only context", "task": project.Ref(), "contextKind": "pr", "pinStatus": "pinned",
	})

	const total = 54
	want := make(map[values.Ref]bool, total)
	for i := range total {
		kind := "file"
		if i%2 == 1 {
			kind = "url"
		}
		fields := values.Map{
			"title": fmt.Sprintf("portal-item-%02d", i), "contextKind": kind, "pinStatus": "unpinned",
			"value": fmt.Sprintf("https://example.test/context/%d", i),
		}
		if i%2 == 0 {
			fields["pane"] = pane.Ref()
		} else {
			fields["task"] = task.Ref()
		}
		record := createPortalRecord(t, proto, "context", fields)
		want[record.Ref()] = true
	}

	h := mountPortalV2(t, proto)
	h.wantNavContext(projectPin.Ref())
	h.wantGroup("Pinned · pr", projectPin.Ref())
	h.selectNavTitle("Context Items")
	effects := h.key("enter")
	h.wantInnerTabs(2, "Context Items", pane.Ref())
	wantPortalPTY(t, effects, "pty.detach", pane.Ref())
	first := h.wantContextPage(1, 50, total)
	window := h.contextRegion().Viewport()
	if rect, ok := h.frame.Layout().RectOf(h.contextRegion().ID()); !ok || window.Height != rect.H {
		t.Fatalf("Context Items viewport height = %d, rendered height = %d", window.Height, rect.H)
	}
	h.key("ctrl+d")
	if got := h.contextRegion().Viewport().Cursor; got != window.Cursor+window.Height/2 {
		t.Fatalf("Context Items Ctrl+D selected row %d from %+v", got, window)
	}
	h.key("ctrl+u")
	h.key("pgdown")
	last := h.wantContextPage(2, total-50, total)
	for _, rs := range []values.RecordSet{first, last} {
		for _, item := range rs.Items() {
			if !want[item.Ref()] {
				t.Fatalf("context pages included an out-of-scope or duplicate ref: %s", item.Ref())
			}
			delete(want, item.Ref())
		}
	}
	if len(want) != 0 {
		t.Fatalf("context items missing from both pages: %v", want)
	}

	h.key("pgup")
	h.wantContextPage(1, 50, total)
	late, _ := last.First()
	h.filterContext(late.Title())
	match, _ := h.wantContextPage(1, 1, 1).First()
	if match.Ref() != late.Ref() {
		t.Fatalf("filter returned %s, want second-page item %s", match.Ref(), late.Ref())
	}
	h.filterContext("")
	h.wantContextPage(1, 50, total)

	file := h.selectContextKind("file")
	h.key("p")
	h.wantPin(file, "pinned")
	h.wantNavContext(projectPin.Ref(), file.Ref())

	url := h.selectContextKind("url")
	h.key("p")
	h.wantPin(url, "pinned")
	h.wantNavContext(projectPin.Ref(), file.Ref(), url.Ref())
	h.wantGroup("Pinned · file", file.Ref())
	h.wantGroup("Pinned · url", url.Ref())

	h.focusNav()
	h.selectNavRef(file.Ref())
	h.keys("z", "c")
	h.wantGroupExpanded("Pinned · file", false)
	h.keys("z", "o")
	h.wantGroupExpanded("Pinned · file", true)
	h.key("tab")

	// Navigation across inner tabs preserves the table and only the pane mounts a PTY.
	effects = h.key("alt+h")
	h.wantInnerTabs(2, pane.Title(), pane.Ref())
	wantPortalPTY(t, effects, "pty.attach", pane.Ref())
	effects = h.key("alt+l")
	h.wantInnerTabs(2, "Context Items", pane.Ref())
	wantPortalPTY(t, effects, "pty.detach", pane.Ref())
	h.wantContextPage(1, 50, total)

	h.selectContextRef(file.Ref())
	h.key("p")
	h.wantPin(file, "unpinned")
	h.wantNavContext(projectPin.Ref(), url.Ref())
	h.selectContextRef(url.Ref())
	h.key("p")
	h.wantPin(url, "unpinned")
	h.wantNavContext(projectPin.Ref())
	h.wantPin(foreign, "pinned")

	effects = h.key("x")
	h.wantInnerTabs(1, pane.Title(), pane.Ref())
	wantPortalPTY(t, effects, "pty.attach", pane.Ref())
	h.key("ctrl+w")
	h.wantInnerTabs(1, pane.Title(), pane.Ref())
}

type portalPaneFixture struct {
	pane, lane, question, document, pin values.Record
}

func seedPortalPane(t *testing.T, proto *subsystems.Prototype, label string) portalPaneFixture {
	t.Helper()
	project := createPortalRecord(t, proto, "task", values.Map{"title": label + " project"})
	task := createPortalRecord(t, proto, "task", values.Map{"title": label + " task", "parent": project.Ref()})
	pane := createPortalRecord(t, proto, "pane", values.Map{
		"title": label + " shell", "task": task.Ref(), "runStatus": "running",
	})
	lane := createPortalRecord(t, proto, "lane", values.Map{"title": label + " lane", "laneStatus": "running"})
	if _, err := lane.Relate("claim", pane.Ref()); err != nil {
		t.Fatal(err)
	}
	question := createPortalRecord(t, proto, "question", values.Map{
		"title": label + " question", "prompt": label + " question", "task": task.Ref(),
	})
	document := createPortalRecord(t, proto, "document", values.Map{
		"title": label + " document", "task": project.Ref(), "body": label + " document body",
	})
	pin := createPortalRecord(t, proto, "context", values.Map{
		"title": label + " pin", "task": task.Ref(), "contextKind": "pr", "pinStatus": "pinned",
	})
	createPortalRecord(t, proto, "context", values.Map{
		"title": label + " unpinned", "pane": pane.Ref(), "contextKind": "url", "pinStatus": "unpinned",
	})
	return portalPaneFixture{pane: pane, lane: lane, question: question, document: document, pin: pin}
}

func createPortalRecord(t *testing.T, proto *subsystems.Prototype, kind string, fields values.Map) values.Record {
	t.Helper()
	rec, err := proto.Records().Create(kind, fields)
	if err != nil {
		t.Fatalf("create %s: %v", kind, err)
	}
	return rec
}

type portalV2Harness struct {
	t      *testing.T
	proto  *subsystems.Prototype
	screen values.Screen
	frame  values.Frame
}

func mountPortalV2(t *testing.T, proto *subsystems.Prototype) *portalV2Harness {
	t.Helper()
	page, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	h := &portalV2Harness{t: t, proto: proto, screen: proto.UI().Mount(page)}
	h.step(values.LayoutEvent{})
	return h
}

func (h *portalV2Harness) step(ev values.InputEvent) []values.Effect {
	h.t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 150, Height: 40}}
	next, frame, effects, err := h.proto.Step(h.screen, ev, target)
	if err != nil {
		h.t.Fatalf("step %v: %v", ev, err)
	}
	h.screen = next
	h.frame = frame
	return effects
}

func (h *portalV2Harness) key(key string) []values.Effect {
	h.t.Helper()
	text := ""
	if len(key) == 1 {
		text = key
	}
	return h.step(values.KeyEvent{Key: key, Text: text})
}

func (h *portalV2Harness) region(id string) values.Region {
	h.t.Helper()
	region, ok := h.screen.Top().Page().RegionByID("portal/" + id)
	if !ok {
		h.t.Fatalf("Portal has no %s region", id)
	}
	return region
}

func (h *portalV2Harness) focusNav() {
	h.t.Helper()
	h.key("tab")
	if got := h.screen.Top().Page().FocusID(); got != h.region("nav").ID() {
		h.t.Fatalf("tab focused %q, want the Portal nav", got)
	}
}

func (h *portalV2Harness) selectNavRef(ref values.Ref) {
	h.t.Helper()
	h.selectNav(ref.String(), func(item values.Record) bool { return item.Ref() == ref })
}

func (h *portalV2Harness) selectNavTitle(title string) {
	h.t.Helper()
	h.selectNav(title, func(item values.Record) bool { return item.Title() == title })
}

func (h *portalV2Harness) selectNav(label string, matches func(values.Record) bool) {
	h.t.Helper()
	region := h.region("nav")
	if got := h.screen.Top().Page().FocusID(); got != region.ID() {
		h.t.Fatalf("select %s with nav out of focus: %s", label, got)
	}
	rows := region.Nav().VisibleItems().Items()
	index := slices.IndexFunc(rows, matches)
	if index < 0 {
		h.t.Fatalf("nav item %s missing from %v", label, portalRefs(rows))
	}
	h.moveCursor(region.Nav().Window().Cursor, index)
	selected, ok := h.region("nav").Selected()
	if !ok || !matches(selected) {
		h.t.Fatalf("nav selected %s, want %s", selected.Ref(), label)
	}
}

func (h *portalV2Harness) keys(keys ...string) {
	h.t.Helper()
	for _, key := range keys {
		h.key(key)
	}
}

func (h *portalV2Harness) moveCursor(from, to int) {
	h.t.Helper()
	for i := from; i < to; i++ {
		h.key("j")
	}
	for i := from; i > to; i-- {
		h.key("k")
	}
}

func (h *portalV2Harness) wantScope(want, other portalPaneFixture) {
	h.t.Helper()
	if got := h.screen.Top().Page().WorkspaceScope(); got != want.pane.Ref() {
		h.t.Fatalf("Portal scope is %s, want %s", got, want.pane.Ref())
	}
	h.wantGroup("Panes", want.pane.Ref(), other.pane.Ref())
	h.wantGroup("Lanes", want.lane.Ref())
	h.wantGroup("Questions", want.question.Ref())
	h.wantGroup("Documents", want.document.Ref())
	h.wantGroup("Pinned · pr", want.pin.Ref())
	h.wantNavContext(want.pin.Ref())
}

func (h *portalV2Harness) wantGroup(label string, want ...values.Ref) {
	h.t.Helper()
	groups := h.region("nav").Nav().Groups()
	for _, group := range groups {
		if group.Label == label {
			got := portalRefs(group.Items.Items())
			if len(got) != len(want) || slices.ContainsFunc(want, func(ref values.Ref) bool { return !slices.Contains(got, ref) }) {
				h.t.Fatalf("group %q contains %v, want %v", label, got, want)
			}
			return
		}
	}
	h.t.Fatalf("nav group %q is missing", label)
}

func (h *portalV2Harness) wantNavContext(want ...values.Ref) {
	h.t.Helper()
	var got []values.Ref
	for _, rec := range h.region("nav").Nav().VisibleItems().Items() {
		if rec.Kind() == "context" {
			got = append(got, rec.Ref())
		}
	}
	if len(got) != len(want) || slices.ContainsFunc(want, func(ref values.Ref) bool { return !slices.Contains(got, ref) }) {
		h.t.Fatalf("Portal nav contains context %v, want %v", got, want)
	}
}

func portalRefs(records []values.Record) []values.Ref {
	refs := make([]values.Ref, 0, len(records))
	for _, record := range records {
		refs = append(refs, record.Ref())
	}
	return refs
}

type projectedPortalNavRow struct {
	Label    string
	Badge    string
	Expanded *bool
	Children []projectedPortalNavRow
}

func (h *portalV2Harness) projectedGroup(label string) projectedPortalNavRow {
	h.t.Helper()
	for _, node := range h.proto.UI().Project(h.screen).Nodes() {
		if node.ID != "z0/portal/nav/view" || node.Kind != "tree" {
			continue
		}
		raw, err := json.Marshal(node.Props["nodes"])
		if err != nil {
			h.t.Fatal(err)
		}
		var groups []projectedPortalNavRow
		if err := json.Unmarshal(raw, &groups); err != nil {
			h.t.Fatal(err)
		}
		for _, group := range groups {
			if group.Label == label {
				return group
			}
		}
	}
	h.t.Fatalf("no projected nav heading %q", label)
	return projectedPortalNavRow{}
}

func (h *portalV2Harness) wantCurrentPane(title string) {
	h.t.Helper()
	var marked []string
	for _, row := range h.projectedGroup("Panes").Children {
		if row.Badge == "current" {
			marked = append(marked, row.Label)
		}
	}
	if !slices.Equal(marked, []string{title}) {
		h.t.Fatalf("marked panes = %q, want %q", marked, title)
	}
}

func (h *portalV2Harness) wantGroupExpanded(label string, want bool) {
	h.t.Helper()
	group := h.projectedGroup(label)
	if group.Expanded == nil {
		h.t.Fatalf("nav group %q does not expose its expansion state", label)
	}
	if *group.Expanded != want {
		h.t.Fatalf("nav group %q expanded = %t, want %t", label, *group.Expanded, want)
	}
}

func (h *portalV2Harness) wantInnerTabCount(count int) values.TabBar {
	h.t.Helper()
	if got := len(h.screen.Tabs().Pages()); got != 1 || h.screen.Tabs().Active() != 0 ||
		h.screen.Top().Page().Route().View != "portal" || h.screen.Top().Z() != 0 {
		h.t.Fatalf("expected the one outer Portal tab, got %d tabs, active=%d, route=%+v, z=%d",
			got, h.screen.Tabs().Active(), h.screen.Top().Page().Route(), h.screen.Top().Z())
	}
	tabs := h.region("focus").InnerTabs()
	if got := len(tabs.Pages()); got != count {
		h.t.Fatalf("Portal has %d inner tabs, want %d", got, count)
	}
	return tabs
}

func (h *portalV2Harness) wantInnerTabs(count int, title string, ref values.Ref) {
	h.t.Helper()
	tabs := h.wantInnerTabCount(count)
	page, ok := tabs.ActivePage()
	if !ok {
		h.t.Fatalf("invalid active inner tab index %d in %d tabs", tabs.Active(), count)
	}
	route := page.Route()
	if route.Ref == nil || *route.Ref != ref {
		h.t.Fatalf("active inner route = %+v, want %s", route, ref)
	}
	for _, node := range h.proto.UI().Project(h.screen).Nodes() {
		if node.ID != "z0/portal/focus/inner-tabs" {
			continue
		}
		if node.Facts["active"] != tabs.Active() || node.Facts["tabs"] != count {
			h.t.Fatalf("inner strip selection = %+v", node.Facts)
		}
		if line := h.paneTabStripLine(); !strings.Contains(line, "["+title+" *]") {
			h.t.Fatalf("inner strip = %q, want active tab %q", line, title)
		}
		return
	}
	h.t.Fatal("missing horizontal inner tab strip")
}

func (h *portalV2Harness) wantTabClosed(ref values.Ref, remaining int) {
	h.t.Helper()
	for _, page := range h.wantInnerTabCount(remaining).Pages() {
		if route := page.Route(); route.Ref != nil && *route.Ref == ref {
			h.t.Fatalf("closed tab %s is still present", ref)
		}
	}
}

func (h *portalV2Harness) wantPaneTabStrip(first, second string) {
	h.t.Helper()
	if line := h.paneTabStripLine(); !strings.Contains(line, first+"  "+second) {
		h.t.Fatalf("pane tab strip = %q, want %q and %q together", line, first, second)
	}
}

func (h *portalV2Harness) paneTabStripLine() string {
	h.t.Helper()
	strip, ok := h.frame.Layout().RectOf("z0/portal/focus/inner-tabs")
	lines := h.frame.Lines()
	if !ok || strip.Y < 0 || strip.Y >= len(lines) || strip.H != 1 {
		h.t.Fatalf("invalid inner tab strip viewport: %+v", strip)
	}
	return lines[strip.Y]
}

func (h *portalV2Harness) contextRegion() values.Region {
	h.t.Helper()
	tabs := h.region("focus").InnerTabs()
	page, ok := tabs.ActivePage()
	if !ok {
		h.t.Fatal("no active inner tab")
	}
	region, ok := page.FocusedRegion()
	if !ok || region.Kind() != values.RegionList || h.screen.Top().Page().FocusID() != h.region("focus").ID() {
		h.t.Fatal("expected the Context Items collection to have focus in the Portal content region")
	}
	return region
}

func (h *portalV2Harness) wantContextPage(page, rows, total int) values.RecordSet {
	h.t.Helper()
	set := h.contextRegion().Nav().Items()
	if !set.IsPaged() || set.PageNumber() != page || set.PageSize() != 50 || set.Len() != rows ||
		set.TotalItems() != total || set.TotalPages() != (total+49)/50 {
		h.t.Fatalf("context set paged=%v, page=%d of %d, size=%d, rows=%d, total=%d; want page=%d, size=50, rows=%d, total=%d",
			set.IsPaged(), set.PageNumber(), set.TotalPages(), set.PageSize(), set.Len(), set.TotalItems(), page, rows, total)
	}
	tree := h.proto.UI().Project(h.screen)
	for _, node := range tree.Nodes() {
		if node.ID == tree.FocusID() && node.Kind == "table" {
			if node.Facts["pageNumber"] != page || node.Facts["totalItems"] != total {
				h.t.Fatalf("focused context table pagination = %+v", node.Facts)
			}
			return set
		}
	}
	h.t.Fatal("Context Items did not focus a projected table")
	return values.RecordSet{}
}

func (h *portalV2Harness) filterContext(text string) {
	h.t.Helper()
	h.keys("/", "ctrl+u")
	if text != "" {
		h.step(values.KeyEvent{Key: "paste", Text: text})
	}
	h.key("enter")
}

func (h *portalV2Harness) selectContextKind(kind string) values.Record {
	h.t.Helper()
	return h.selectContext(kind, func(rec values.Record) bool {
		return rec.Field("contextKind").DisplayText() == kind
	})
}

func (h *portalV2Harness) selectContextRef(ref values.Ref) {
	h.t.Helper()
	h.selectContext(ref.String(), func(rec values.Record) bool { return rec.Ref() == ref })
}

func (h *portalV2Harness) selectContext(label string, matches func(values.Record) bool) values.Record {
	h.t.Helper()
	nav := h.contextRegion().Nav()
	rows := nav.VisibleItems().Items()
	index := slices.IndexFunc(rows, matches)
	if index < 0 {
		h.t.Fatalf("context page has no row matching %s", label)
	}
	h.moveCursor(nav.Window().Cursor, index)
	rec, ok := h.contextRegion().Selected()
	if !ok || rec.Ref() != rows[index].Ref() {
		h.t.Fatalf("context selected %s, want %s", rec.Ref(), rows[index].Ref())
	}
	return rec
}

func (h *portalV2Harness) wantPin(rec values.Record, want string) {
	h.t.Helper()
	current, err := h.proto.Records().Load(rec.Ref())
	if err != nil {
		h.t.Fatal(err)
	}
	if got := current.Field("pinStatus").DisplayText(); got != want {
		h.t.Fatalf("%s pinStatus = %q, want %q", rec.Ref(), got, want)
	}
}

func wantPortalPTY(t *testing.T, effects []values.Effect, kind string, pane values.Ref) {
	t.Helper()
	for _, effect := range effects {
		if effect.Kind == kind && effect.PaneID == pane.ID {
			if kind == "pty.attach" && (effect.Width <= 0 || effect.Height <= 0) {
				t.Fatalf("PTY attach lacks viewport dimensions: %+v", effect)
			}
			return
		}
	}
	t.Fatalf("no %s for %s in %+v", kind, pane, effects)
}
