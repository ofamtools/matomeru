package rendering

import (
	"crypto/sha256"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

type markdownGeometryEntry struct {
	key    [32]byte
	blocks []int
}

// measuredLayout carries native scroll geometry across the rendering boundary.
func (e *engine) measuredLayout(solved layout.Solved, root ui.ViewNode, theme ui.Theme) values.Layout {
	scrolls := make(map[string]values.ScrollGeometry, len(solved.Scrolls))
	for id, info := range solved.Scrolls {
		scrolls[id] = values.ScrollGeometry{
			ContentHeight: info.ContentH, ViewportHeight: info.ViewH,
			Offset: info.Offset, MaxOffset: info.MaxOff,
		}
	}
	active := map[string]markdownGeometryEntry{}
	e.indexScrollGeometry(root, solved, theme, scrolls, active)
	e.markdownGeometry = active
	return layoutOf(solved, root).WithScrolls(scrolls)
}

func (e *engine) indexScrollGeometry(node ui.ViewNode, solved layout.Solved, theme ui.Theme, scrolls map[string]values.ScrollGeometry, active map[string]markdownGeometryEntry) {
	if geometry, ok := scrolls[node.ID]; ok {
		info := solved.Scrolls[node.ID]
		for _, child := range node.Children {
			if child.Kind != ui.KindMarkdown {
				continue
			}
			if rect, ok := info.ChildRects[child.ID]; ok {
				geometry.BlockOffsets = e.markdownBlockOffsets(child, rect.W, theme, active)
				scrolls[node.ID] = geometry
			}
		}
	}
	for _, child := range node.Children {
		e.indexScrollGeometry(child, solved, theme, scrolls, active)
	}
	if focusRegion, _ := node.Facts["focusRegion"].(bool); focusRegion && node.Ref != nil {
		for _, child := range node.Children {
			if slices.Contains(child.Traits, "scroll") {
				if geometry, ok := scrolls[child.ID]; ok {
					scrolls[node.Ref.ID] = geometry
				}
				break
			}
		}
	}
}

// markdownBlockOffsets measures prefixes with the same renderer as the view.
// A single latest entry per visible node avoids repeating prefix measurement on
// cursor movement; resizing, content, node props, and theme all invalidate it.
func (e *engine) markdownBlockOffsets(node ui.ViewNode, width int, theme ui.Theme, active map[string]markdownGeometryEntry) []int {
	encoded, err := json.Marshal(struct {
		Node  ui.ViewNode
		Width int
		Theme ui.Theme
	}{node, width, theme})
	key := sha256.Sum256(encoded)
	if cached, ok := e.markdownGeometry[node.ID]; ok && err == nil && cached.key == key {
		active[node.ID] = cached
		return slices.Clone(cached.blocks)
	}
	source, _ := node.Props["markdown"].(string)
	blocks := measureMarkdownBlocks(node, source, width, theme)
	if err == nil {
		active[node.ID] = markdownGeometryEntry{key: key, blocks: slices.Clone(blocks)}
	}
	return blocks
}

func measureMarkdownBlocks(node ui.ViewNode, source string, width int, theme ui.Theme) []int {
	lines := strings.Split(source, "\n")
	headings := map[int]int{}
	for _, heading := range ui.MarkdownHeadings(source) {
		headings[heading.Line] = heading.Level
	}
	var offsets []int
	for _, i := range values.MarkdownBlockStarts(source) {
		prefix := strings.Join(lines[:i], "\n")
		if strings.TrimSpace(prefix) == "" {
			offsets = append(offsets, 0)
			continue
		}
		probe := "x"
		if level, ok := headings[i]; ok {
			probe = strings.Repeat("#", level) + " x"
		}
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
			probe = lines[i] + "\nx\n```"
		}
		// Preserve source separators and block syntax. A one-character probe
		// makes the start measurable without duplicating Markdown layout rules.
		total := measureMarkdownPrefix(node, prefix+"\n"+probe, width, theme)
		probeHeight := measureMarkdownPrefix(node, probe, width, theme)
		offsets = append(offsets, max(0, total-probeHeight))
	}
	return offsets
}

func measureMarkdownPrefix(node ui.ViewNode, source string, width int, theme ui.Theme) int {
	node.Props = maps.Clone(node.Props)
	node.Props["markdown"] = source
	node.ID = "measure.body"
	root := ui.ViewNode{ID: "measure.scroll", Kind: ui.KindScroll, Props: map[string]any{"offset": 0}, Children: []ui.ViewNode{node}}
	// A prefix with a subsequent block overflows one row. One extra column
	// compensates for the native scrollbar, retaining the solved content width.
	// Standalone one-character probes fit either width and measure identically.
	measured := ui.Measure(root, theme, "", max(1, width)+1, 1)
	return measured.Scrolls[root.ID].ContentH
}
