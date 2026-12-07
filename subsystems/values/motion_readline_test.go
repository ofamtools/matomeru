package values

import (
	"fmt"
	"strings"
	"testing"
)

func TestViewportMotions(t *testing.T) {
	initial := Window{Cursor: 35, Offset: 30, Height: 10, Total: 100, ScrollOff: 2}
	axis := AxisFromWindow(initial)
	for _, tc := range []struct {
		name string
		dir  Dir
		unit Unit
		want int
	}{
		{"half down", DirDown, UnitHalfPage, 40}, {"half up", DirUp, UnitHalfPage, 30},
		{"page down", DirDown, UnitPage, 45}, {"page up", DirUp, UnitPage, 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := axis.Move(Motion{Direction: tc.dir, Unit: tc.unit}).Window.Cursor; got != tc.want {
				t.Fatalf("cursor=%d want %d", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		anchor string
		want   int
	}{{"top", 32}, {"middle", 34}, {"bottom", 37}} {
		res := axis.JumpViewport(tc.anchor)
		if res.Window.Cursor != tc.want || res.Window.Offset != 30 {
			t.Errorf("jump %s=%+v", tc.anchor, res)
		}
	}
	for _, tc := range []struct {
		anchor string
		want   int
	}{{"top", 35}, {"center", 30}, {"bottom", 26}} {
		res := axis.AnchorViewport(tc.anchor)
		if res.Window.Offset != tc.want || res.Window.Cursor != 35 {
			t.Errorf("anchor %s=%+v", tc.anchor, res)
		}
	}
	if axis.Window() != initial {
		t.Fatal("immutable axis changed")
	}
}

func TestViewportScrollPinsSelectionAndReportsOffsetMovement(t *testing.T) {
	w := Window{Cursor: 5, Offset: 3, Height: 5, Total: 20, ScrollOff: 2}
	down := w.ScrollViewport(1)
	if down.Window.Cursor != 5 || down.Window.Offset != 4 || !down.Moved {
		t.Fatalf("scroll down=%+v", down)
	}
	up := w.ScrollViewport(-1)
	if up.Window.Cursor != 5 || up.Window.Offset != 2 || !up.Moved {
		t.Fatalf("scroll up=%+v", up)
	}
	if got := w.ScrollViewport(4).Window; got.Cursor != 7 || got.Offset != 7 {
		t.Fatalf("push top=%+v", got)
	}
	if got := (Window{Cursor: 7, Offset: 3, Height: 5, Total: 20}).ScrollViewport(-2).Window; got.Cursor != 5 || got.Offset != 1 {
		t.Fatalf("push bottom=%+v", got)
	}
	if got := w.ScrollViewport(100).Window; got.Offset != 15 || got.Cursor != 15 {
		t.Fatalf("bottom clamp=%+v", got)
	}
	for _, w := range []Window{{}, {Cursor: 1, Total: 2, Height: 8}, {Cursor: 1, Total: 2, Height: 0}} {
		for _, result := range []MotionResult{w.ScrollViewport(1), w.ScrollViewport(-1), w.AnchorViewport("center"), w.JumpViewport("middle")} {
			if result.Window.Offset != 0 || result.Window.Cursor < 0 || result.Window.Cursor >= max(1, w.Total) {
				t.Fatalf("small window %+v => %+v", w, result)
			}
		}
	}
}

func TestFindCharTextAndTitles(t *testing.T) {
	text := []rune("aλbλcλd")
	for _, tc := range []struct {
		name   string
		cursor int
		fc     FindChar
		want   int
		found  bool
	}{
		{"f", 0, FindChar{'λ', true, false}, 1, true}, {"t", 0, FindChar{'λ', true, true}, 0, true},
		{"F", 6, FindChar{'λ', false, false}, 5, true}, {"T", 6, FindChar{'λ', false, true}, 6, true},
		{"exclude current", 1, FindChar{'λ', true, false}, 3, true}, {"missing", 0, FindChar{'z', true, false}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, found := FindInText(text, tc.cursor, tc.fc)
			if got != tc.want || found != tc.found {
				t.Fatalf("got %d,%t want %d,%t", got, found, tc.want, tc.found)
			}
		})
	}
	if got, ok := RepeatFindInText(text, 0, FindChar{'λ', true, true}); !ok || got != 2 {
		t.Fatalf("repeat till=%d,%t", got, ok)
	}
	if got, ok := RepeatFindInText(text, 6, FindChar{'λ', false, true}); !ok || got != 4 {
		t.Fatalf("reverse till=%d,%t", got, ok)
	}
	titles := []string{"Alpha", "beta", "", "Beta", "zeta", "βeta"}
	for _, tc := range []struct {
		cursor int
		fc     FindChar
		want   int
	}{{0, FindChar{'B', true, false}, 1}, {0, FindChar{'b', true, true}, 0}, {4, FindChar{'b', false, false}, 3}, {4, FindChar{'b', false, true}, 4}, {0, FindChar{'Β', true, false}, 5}} {
		if got, ok := FindInTitles(titles, tc.cursor, tc.fc); !ok || got != tc.want {
			t.Fatalf("title find %+v=%d,%t", tc, got, ok)
		}
	}
	if got, ok := RepeatFindInTitles(titles, 0, FindChar{'b', true, true}); !ok || got != 2 {
		t.Fatalf("title repeat=%d,%t", got, ok)
	}
}

func motionRows(titles ...string) RecordSet {
	rows := make([]Record, len(titles))
	for i, title := range titles {
		rows[i] = NewRecord(Ref{Kind: "example", ID: fmt.Sprint(i)}, Schema{}, Map{"title": title}, nil, nil)
	}
	return NewRecordSet(rows, nil)
}

func TestNavPolymorphicBoundariesAndFind(t *testing.T) {
	flat := NewNav("flat", motionRows("Alpha", "Beta", "Gamma", "Bravo", "Delta", "Bison")).WithViewport(3, 0)
	if flat.LineBoundary(true).Window().Cursor != 5 {
		t.Fatal("flat end")
	}
	if flat.LineBoundary(true).LineBoundary(false).Window().Cursor != 0 {
		t.Fatal("flat start")
	}
	first := flat.FindChar(FindChar{'b', true, false})
	if first.Window().Cursor != 1 || first.RepeatFind(false).Window().Cursor != 3 || first.RepeatFind(false).RepeatFind(true).Window().Cursor != 1 {
		t.Fatal("find/repeat/reverse")
	}
	if first.RepeatFind(false).RepeatFind(true).RepeatFind(false).Window().Cursor != 3 {
		t.Fatal("reverse changed remembered direction")
	}
	till := flat.FindChar(FindChar{'b', true, true})
	if till.Window().Cursor != 0 || till.RepeatFind(false).Window().Cursor != 2 {
		t.Fatal("till repeat did not advance")
	}
	if flat.lastFind != nil {
		t.Fatal("find mutated original")
	}
	groups := NewGroupedNav("groups", NewGroup("one", motionRows("a", "b")), NewGroup("two", motionRows("c", "d", "e")), NewGroup("empty", motionRows()), NewGroup("three", motionRows("f")))
	groups = groups.atIndex(3)
	if groups.LineBoundary(false).Window().Cursor != 2 || groups.LineBoundary(true).Window().Cursor != 4 {
		t.Fatal("group boundaries")
	}
	if groups.MoveBlock(false).Window().Cursor != 0 || groups.MoveBlock(true).Window().Cursor != 5 {
		t.Fatal("group block jump")
	}
	if _, ok := flat.Horizontal(false); ok {
		t.Fatal("flat left must bubble")
	}
	if _, ok := flat.Horizontal(true); ok {
		t.Fatal("flat right must bubble")
	}
}

func TestOutlinePolymorphicMotions(t *testing.T) {
	rows := NewRecordSet([]Record{outlineRecord("root", "", 1), outlineRecord("a", "root", 1), outlineRecord("a1", "a", 1), outlineRecord("b", "root", 2), outlineRecord("c", "root", 3), outlineRecord("next", "", 2)}, nil)
	nav := NewNav("tree", rows).WithOutline(OutlineConfig{Parent: "above", Order: "rank"})
	a := nav.atIndex(1)
	if got, _ := a.LineBoundary(true).Selected(); got.Ref() != outlineRef("c") {
		t.Fatalf("last sibling=%v", got.Ref())
	}
	if got, _ := a.MoveBlock(true).Selected(); got.Ref() != outlineRef("b") {
		t.Fatalf("next sibling=%v", got.Ref())
	}
	if got, _ := a.atIndex(3).MoveBlock(false).Selected(); got.Ref() != outlineRef("a") {
		t.Fatalf("prev sibling=%v", got.Ref())
	}
	closed, handled := nav.Horizontal(false)
	if !handled || closed.VisibleItems().Len() != 2 || nav.VisibleItems().Len() != 6 {
		t.Fatal("close immutable fold")
	}
	if _, handled = closed.Horizontal(false); handled {
		t.Fatal("closed root left must bubble")
	}
	opened, handled := closed.Horizontal(true)
	if !handled || opened.VisibleItems().Len() != 6 {
		t.Fatal("right opens fold")
	}
	child, handled := opened.Horizontal(true)
	if selected, _ := child.Selected(); !handled || selected.Ref() != outlineRef("a") {
		t.Fatal("right enters child")
	}
	leaf := nav.atIndex(2)
	if _, handled = leaf.Horizontal(true); handled {
		t.Fatal("leaf right must bubble")
	}
	parent, handled := leaf.Horizontal(false)
	if selected, _ := parent.Selected(); !handled || selected.Ref() != outlineRef("a") {
		t.Fatal("left enters parent")
	}
}

func TestMarkdownScrollGeometry(t *testing.T) {
	lines := []string{"# One", "paragraph", "", "second", "continuation", "", "# Two", "body", "", "third", "tail", "tail", "tail", "tail", "tail"}
	region := NewRegion(RegionSpec{ID: "md", Kind: RegionMarkdown, Markdown: strings.Join(lines, "\n")}).WithViewport(3, 0)
	if got := region.Move(Motion{Direction: DirDown, Unit: UnitHalfPage}).ScrollOffset(); got != 1 {
		t.Fatalf("half down=%d", got)
	}
	if got := region.Move(Motion{Direction: DirDown, Unit: UnitPage}).ScrollOffset(); got != 3 {
		t.Fatalf("page down=%d", got)
	}
	if got := region.moveBlock(true).ScrollOffset(); got != 3 {
		t.Fatalf("next paragraph=%d", got)
	}
	if got := region.moveBlock(true).moveBlock(true).ScrollOffset(); got != 6 {
		t.Fatalf("next heading=%d", got)
	}
	if got := region.markdownAt(6).moveBlock(false).ScrollOffset(); got != 3 {
		t.Fatalf("previous paragraph=%d", got)
	}
	if got := region.lineBoundary(true).ScrollOffset(); got != 12 {
		t.Fatalf("end=%d", got)
	}
	if got := region.lineBoundary(true).lineBoundary(false).ScrollOffset(); got != 0 {
		t.Fatalf("start=%d", got)
	}
	if got := region.markdownAt(6).markdownViewport("scroll", "", -1).ScrollOffset(); got != 5 {
		t.Fatalf("scroll up=%d", got)
	}
	if region.ScrollOffset() != 0 {
		t.Fatal("markdown mutation")
	}
}

func TestLayoutFeedbackPreservesAnchorsAndScroll(t *testing.T) {
	titles := make([]string, 80)
	for i := range titles {
		titles[i] = fmt.Sprint(i)
	}
	nav := NewNav("rows", motionRows(titles...)).WithViewport(10, 2).atIndex(35)
	region := NewRegion(RegionSpec{ID: "rows", Kind: RegionList, Nav: nav.AnchorViewport("top")})
	page := NewPage(PageSpec{ID: "page", Regions: []Region{region}})
	screen := NewScreen(page, "", Size{Width: 80, Height: 24})
	layout := NewLayout(map[string]Rect{"rows": {W: 50, H: 10}})
	screen = screen.WithLayout(layout)
	got, _ := screen.Top().Page().RegionByID("rows")
	if got.Nav().Window().Offset != 35 {
		t.Fatalf("layout undid top anchor: %+v", got.Nav().Window())
	}
	screen = screen.UpdateRegion("rows", func(r Region) Region { r.nav = r.nav.ScrollViewport(1); return r }).WithLayout(layout)
	got, _ = screen.Top().Page().RegionByID("rows")
	if got.Nav().Window().Offset != 36 || got.Nav().Window().Cursor != 36 {
		t.Fatalf("layout undid viewport scroll: %+v", got.Nav().Window())
	}
	screen = screen.WithLayout(NewLayout(map[string]Rect{"rows": {W: 50, H: 5}}))
	got, _ = screen.Top().Page().RegionByID("rows")
	if got.Nav().Window().Height != 5 || got.Nav().Window().Offset != 36 {
		t.Fatalf("resize=%+v", got.Nav().Window())
	}
}
