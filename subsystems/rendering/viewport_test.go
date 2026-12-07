package rendering

import (
	"encoding/json"
	"testing"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
	"ofam.dev/ochazuke/ui"
)

func TestRegionViewportUsesSolvedContentIdentity(t *testing.T) {
	var root ui.ViewNode
	err := json.Unmarshal([]byte(`{
  "id":"arbitrary-panel","kind":"panel","border":true,
  "ref":{"kind":"list","id":"logical-region"},"facts":{"focusRegion":true},
  "children":[
   {"id":"arbitrary-input","kind":"input","props":{"value":"filter"}},
   {"id":"arbitrary-content","kind":"scroll","traits":["scroll"],"children":[
    {"id":"arbitrary-body","kind":"markdown","props":{"markdown":"one\ntwo\nthree"}}
   ]}
  ]
 }`), &root)
	if err != nil {
		t.Fatal(err)
	}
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
