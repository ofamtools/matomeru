package rendering

import (
	"testing"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

func TestRegionViewportUsesSolvedContentIdentity(t *testing.T) {
	root := ui.ViewNode{ID: "arbitrary-panel", Kind: ui.KindPanel, Border: true, Ref: &core.Ref{Kind: "list", ID: "logical-region"}, Facts: map[string]any{"focusRegion": true}, Children: []ui.ViewNode{
		{ID: "arbitrary-input", Kind: ui.KindInput, Props: map[string]any{"value": "filter"}},
		{ID: "arbitrary-content", Kind: ui.KindScroll, Traits: []string{"scroll"}, Children: []ui.ViewNode{{ID: "arbitrary-body", Kind: ui.KindMarkdown, Props: map[string]any{"markdown": "one\ntwo\nthree"}}}},
	}}
	screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "page", Regions: []values.Region{values.NewRegion(values.RegionSpec{ID: "logical-region", Kind: values.RegionMarkdown, Markdown: "one\ntwo\nthree"})}}), "", testSize)
	tree := viewtree.New(root, "arbitrary-content", nil, nil, screen)
	frame := paint(t, newEngine(), tree, values.SurfaceJSON)
	content, ok := frame.Layout().RectOf("arbitrary-content")
	if !ok || content.H <= 0 {
		t.Fatalf("content rect=%+v,%t", content, ok)
	}
	alias, ok := frame.Layout().RectOf("logical-region")
	if !ok || alias != content {
		t.Fatalf("logical viewport=%+v,%t; content=%+v", alias, ok, content)
	}
	measured := screen.WithLayout(frame.Layout())
	region, _ := measured.Top().Page().RegionByID("logical-region")
	if region.MarkdownWindow().Height != content.H {
		t.Fatalf("region height=%d; solved height=%d", region.MarkdownWindow().Height, content.H)
	}
}
