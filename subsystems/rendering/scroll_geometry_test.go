package rendering

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ofam.dev/ochazuke/ui"
)

func markdownScrollRoot(t *testing.T, source string, offset int) ui.ViewNode {
	t.Helper()
	var root ui.ViewNode
	if err := json.Unmarshal([]byte(`{"ref":{"kind":"list","id":"doc"}}`), &root); err != nil {
		t.Fatal(err)
	}
	root.ID, root.Kind = "region", ui.KindVStack
	root.Facts = map[string]any{"focusRegion": true}
	root.Children = []ui.ViewNode{{
		ID: "viewport", Kind: ui.KindScroll, Focusable: true, Traits: []string{"scroll"}, Props: map[string]any{"offset": offset}, Children: []ui.ViewNode{{ID: "body", Kind: ui.KindMarkdown, Props: map[string]any{"markdown": source}}},
	}}
	return root
}

func TestNativeMarkdownScrollGeometry(t *testing.T) {
	source := strings.Repeat("wrapped words ", 25) + "\n\n## Second\n\n" + strings.Repeat("last paragraph ", 20)
	root := markdownScrollRoot(t, source, 0)
	theme := ui.DefaultDarkTheme()
	_, solved := ui.Render(root, theme, "viewport", 24, 6)
	e := newEngine()
	layout := e.measuredLayout(solved, root, theme)
	geometry, ok := layout.ScrollOf("doc")
	if !ok {
		t.Fatal("no region scroll geometry")
	}
	native := solved.Scrolls["viewport"]
	if geometry.ContentHeight != native.ContentH || geometry.ViewportHeight != native.ViewH || geometry.MaxOffset != native.MaxOff || geometry.Offset != native.Offset {
		t.Fatalf("geometry = %+v native = %+v", geometry, native)
	}
	if geometry.ContentHeight <= len(strings.Split(source, "\n")) {
		t.Fatal("rendered extent still counts source lines")
	}
	if len(geometry.BlockOffsets) != 3 || geometry.BlockOffsets[0] != 0 {
		t.Fatalf("blocks = %v", geometry.BlockOffsets)
	}
	root = markdownScrollRoot(t, source, geometry.BlockOffsets[1])
	frame, _ := ui.Render(root, theme, "viewport", 24, 6)
	firstLine := strings.Split(StripEscapes(frame.ANSI), "\n")[0]
	if !strings.Contains(firstLine, "Second") {
		t.Fatalf("heading target first line = %q", firstLine)
	}
	root = markdownScrollRoot(t, source, geometry.MaxOffset)
	_, bottom := ui.Render(root, theme, "viewport", 24, 6)
	if bottom.Scrolls["viewport"].Offset != geometry.MaxOffset {
		t.Fatal("bottom offset differs")
	}
}

func TestMarkdownGeometryCacheInvalidation(t *testing.T) {
	e := newEngine()
	theme := ui.DefaultDarkTheme()
	source := strings.Repeat("words ", 30) + "\n\n## Heading"
	node := ui.ViewNode{ID: "doc", Kind: ui.KindMarkdown, Props: map[string]any{"markdown": source}}
	active := map[string]markdownGeometryEntry{}
	wide := e.markdownBlockOffsets(node, 30, theme, active)
	e.markdownGeometry = active
	active = map[string]markdownGeometryEntry{}
	first := e.markdownGeometry["doc"].key
	wide[0] = 999
	if got := e.markdownBlockOffsets(node, 30, theme, active); got[0] != 0 {
		t.Fatal("returned blocks alias cached blocks")
	}
	narrow := e.markdownBlockOffsets(node, 10, theme, active)
	if active["doc"].key == first || narrow[1] <= e.markdownGeometry["doc"].blocks[1] {
		t.Fatal("width did not invalidate measurement")
	}
	node.Props["markdown"] = "short\n\n## Heading"
	short := e.markdownBlockOffsets(node, 10, theme, active)
	if short[1] >= narrow[1] {
		t.Fatal("source did not invalidate measurement")
	}
	if slices.Equal(short, narrow) {
		t.Fatal("source mapping unchanged")
	}
	_, solved := ui.Render(ui.ViewNode{ID: "plain", Kind: ui.KindText, Props: map[string]any{"text": "plain"}}, theme, "", 10, 4)
	e.measuredLayout(solved, ui.ViewNode{ID: "plain", Kind: ui.KindText}, theme)
	if len(e.markdownGeometry) != 0 {
		t.Fatal("cache retained absent nodes")
	}
}

func TestMarkdownBlockPrefixPlacement(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		labels       []string
	}{
		{"adjacent headings", "# First\n## Second\n### Third\n\n" + strings.Repeat("tail ", 50), []string{"First", "Second", "Third", "tail"}},
		{"heading body", "# First\nBody paragraph\n\n" + strings.Repeat("tail ", 50), []string{"First", "Body paragraph", "tail"}},
		{"leading blanks", "\n\n## First\n\nSecond paragraph\n\n" + strings.Repeat("tail ", 50), []string{"First", "Second paragraph", "tail"}},
		{"wrapped paragraph", strings.Repeat("long paragraph ", 12) + "\n\nSecond paragraph\n\n" + strings.Repeat("tail ", 50), []string{"long paragraph", "Second paragraph", "tail"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme := ui.DefaultDarkTheme()
			root := markdownScrollRoot(t, tc.source, 0)
			_, solved := ui.Render(root, theme, "viewport", 24, 3)
			geometry, _ := newEngine().measuredLayout(solved, root, theme).ScrollOf("doc")
			if len(geometry.BlockOffsets) != len(tc.labels) {
				t.Fatalf("blocks %v labels %v", geometry.BlockOffsets, tc.labels)
			}
			for i, label := range tc.labels {
				frame, _ := ui.Render(markdownScrollRoot(t, tc.source, geometry.BlockOffsets[i]), theme, "viewport", 24, 3)
				first := strings.Split(StripEscapes(frame.ANSI), "\n")[0]
				if !strings.Contains(first, label) {
					t.Fatalf("block %d at %d: %q lacks %q", i, geometry.BlockOffsets[i], first, label)
				}
			}
		})
	}
}
