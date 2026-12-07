package navigation

import (
	"reflect"
	"testing"

	"ofam.dev/matomeru/subsystems/values"
)

func TestAxisMotion(t *testing.T) {
	win := values.Window{Cursor: 3, Offset: 1, Height: 4, Total: 12, ScrollOff: 1}
	axis := NewAxis(win)
	if axis.IsEmpty() || axis.AtTop() || axis.AtBottom() || axis.Cursor() != 3 || axis.Offset() != 1 || axis.Height() != 4 || axis.Total() != 12 {
		t.Fatalf("unexpected initial axis: %+v", axis.Window())
	}
	motion := values.Motion{Direction: values.DirDown, Unit: values.UnitHalfPage}
	result := Move(win, motion)
	if expected := axis.Move(motion); !reflect.DeepEqual(result, expected) {
		t.Fatalf("Move = %+v, axis Move = %+v", result, expected)
	}
	if !result.Moved || result.HitEdge != "" || result.Window.Cursor != 5 || result.Window.Offset != 3 {
		t.Fatalf("half page movement = %+v", result)
	}
	adjusted := NewAxis(values.Window{Cursor: 9, Offset: 0, Height: 4, Total: 12, ScrollOff: 1}).EnsureVisible()
	if start, end := adjusted.VisibleRange(); start != 7 || end != 11 {
		t.Fatalf("visible range = [%d, %d)", start, end)
	}
	bottom, edge := axis.MoveTo(100, false)
	if edge != values.DirBottom || !AtBottom(bottom.Window()) || bottom.Window() != axis.JumpBottom().Window() {
		t.Fatalf("clamp = %+v, edge %q", bottom.Window(), edge)
	}
	wrapped, edge := bottom.MoveTo(12, true)
	if edge != "" || !wrapped.AtTop() || wrapped.Window() != bottom.JumpTop().Window() {
		t.Fatalf("wrap = %+v, edge %q", wrapped.Window(), edge)
	}
	if axis.Window() != win {
		t.Fatalf("movement mutated starting window: %+v", axis.Window())
	}
	empty := NewAxis(values.Window{Height: 4})
	facts := empty.Facts()
	if facts["empty"] != true || facts["atTop"] != true || facts["atBottom"] != true || !empty.IsEmpty() {
		t.Fatalf("empty facts = %v", facts)
	}
	if lo, hi := NewAxis(values.Window{Total: 20}).VisibleRange(); lo != 0 || hi != 20 {
		t.Fatalf("unbounded range = [%d, %d)", lo, hi)
	}
}

func TestSpatialNeighbors(t *testing.T) {
	layout := values.NewLayout(map[string]values.Rect{
		"current": {X: 0, Y: 0, W: 2, H: 2},
		"b":       {X: 2, Y: 1, W: 2, H: 2},
		"a":       {X: 2, Y: -1, W: 2, H: 2},
		"far":     {X: 4, Y: 0, W: 2, H: 2},
	})
	grid := NewGrid(layout)
	for _, tc := range []struct {
		from string
		dir  values.Dir
		want string
	}{
		{"current", values.DirRight, "a"},
		{"current", values.DirLeft, ""},
		{"missing", values.DirRight, ""},
	} {
		t.Run(tc.from+"/"+string(tc.dir), func(t *testing.T) {
			t.Parallel()
			id, ok := grid.Neighbor(tc.from, tc.dir)
			if id != tc.want || ok != (tc.want != "") {
				t.Fatalf("neighbor = %q, %t, want %q", id, ok, tc.want)
			}
			if got, found := Neighbor(layout, tc.from, tc.dir); got != id || found != ok {
				t.Fatalf("mirror neighbor = %q, %t", got, found)
			}
		})
	}
}

func TestLayers(t *testing.T) {
	page := func(id string) values.Page {
		return values.NewPage(values.PageSpec{ID: id, Regions: []values.Region{values.NewRegion(values.RegionSpec{ID: id + "-region"})}})
	}
	base := NewLayers(page("base"))
	pushed := base.Push(page("modal")).Push(page("nested"))
	if base.Depth() != 1 || base.HasOverlay() || pushed.Depth() != 3 || !pushed.HasOverlay() {
		t.Fatalf("base depth %d, overlay depth %d", base.Depth(), pushed.Depth())
	}
	if top := pushed.Top(); top.Z() != 2 || top.Page().FocusID() != "nested-region" || pushed.Base().Page().ID() != "base" {
		t.Fatalf("unexpected layer focus: %d %s (base %s)", top.Z(), top.Page().FocusID(), pushed.Base().Page().ID())
	}
	layers := pushed.Layers()
	layers[2] = values.Layer{}
	if pushed.Top().Page().ID() != "nested" || pushed.Pop().Top().Page().ID() != "modal" || base.Pop().Top().Page().ID() != "base" {
		t.Fatal("layers were mutable or pop did not restore the prior layer")
	}
	tab := pushed.OpenTab(page("tab"))
	if tab.HasOverlay() || tab.Depth() != 1 || tab.Top().Z() != 0 || tab.Base().Page().ID() != "tab" {
		t.Fatalf("new tab has %d layers with top Z=%d and base %q", tab.Depth(), tab.Top().Z(), tab.Base().Page().ID())
	}
}

func TestHistoryBranchesAndOwnsRouteContainers(t *testing.T) {
	start := NewHistory()
	if _, ok := start.Current(); ok || start.CanBack() || start.CanForward() {
		t.Fatal("empty history can navigate")
	}
	r := values.Route{View: "one", Ref: &values.Ref{ID: "original"}, Params: values.Map{"title": "Original"},
		SetSpec: &values.QuerySpec{Where: values.Map{"status": "open"}, Hops: []string{"parent"}, Page: values.NewPagination(2, 1)}}
	history := start.Visit(r).Visit(values.Route{View: "two"}).Visit(values.Route{View: "three"})
	r.Ref.ID = "changed"
	r.Params["title"] = "Changed"
	r.SetSpec.Where["status"] = "closed"
	r.SetSpec.Hops[0] = "other"
	*r.SetSpec.Page = *values.NewPagination(3, 1)

	back, route, ok := history.Back()
	if !ok || route.View != "two" || !back.CanBack() || !back.CanForward() {
		t.Fatalf("back = %q, %t", route.View, ok)
	}
	_, forward, ok := back.Forward()
	if !ok || forward.View != "three" || history.CanForward() {
		t.Fatalf("forward = %q, %t", forward.View, ok)
	}
	first, route, ok := back.Back()
	if !ok || first.CanBack() || route.Ref.ID != "original" || route.Params["title"] != "Original" ||
		route.SetSpec.Where["status"] != "open" || route.SetSpec.Hops[0] != "parent" || route.SetSpec.Page.PageNumber() != 2 {
		t.Fatalf("first route lost its snapshot: %+v", route)
	}
	route.Ref.ID = "changed again"
	trail := first.Trail()
	trail[0].Params["title"] = "Changed again"
	current, _ := first.Current()
	if current.Ref.ID != "original" || current.Params["title"] != "Original" {
		t.Fatalf("history let a read mutate its route: %+v", current)
	}
	branched := back.Visit(values.Route{View: "four"})
	if branched.CanForward() || branched.Trail()[2].View != "four" || history.Trail()[2].View != "three" {
		t.Fatal("branching changed the wrong trail")
	}
}
