package rendering

import (
	"slices"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

// renderThemeSamples gives each declared sample its own theme and focus.
// The outer frame sees the sample as a raw leaf with no focus or key targets.
func (e *engine) renderThemeSamples(root ui.ViewNode, base ui.Theme, focusID string, size values.Size) ui.ViewNode {
	if !containsThemeSample(root) {
		return root
	}
	// Use the outer renderer's scroll state in both passes so the measured
	// viewport and the final frame agree after a cursor move or resize.
	_, geometry := e.renderer.Render(root, base, focusID, size.Width, size.Height)
	return paintThemeSamples(root, base, geometry.InnerRects)
}

func containsThemeSample(node ui.ViewNode) bool {
	_, isSample := node.Props["themeSample"].(ui.ViewNode)
	return node.Kind == ui.KindRaw && isSample || slices.ContainsFunc(node.Children, containsThemeSample)
}

func paintThemeSamples(node ui.ViewNode, base ui.Theme, rects map[string]layout.Rect) ui.ViewNode {
	if sample, ok := node.Props["themeSample"].(ui.ViewNode); node.Kind == ui.KindRaw && ok {
		rect := rects[node.ID]
		focus, _ := node.Props["sampleFocus"].(string)
		preset, _ := node.Props["sampleFocusColor"].(string)
		if rect.W > 0 && rect.H > 0 {
			frame, _ := ui.Render(sample, base.WithFocusColor(preset), focus, rect.W, rect.H)
			node.Props = map[string]any{"ansi": frame.ANSI}
		}
		return node
	}
	node.Children = slices.Clone(node.Children)
	for i, child := range node.Children {
		node.Children[i] = paintThemeSamples(child, base, rects)
	}
	return node
}
