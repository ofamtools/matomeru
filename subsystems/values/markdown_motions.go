package values

import (
	"slices"
	"strings"
)

// MarkdownWindow describes the measured rendered viewport, using source lines
// until the first layout is available.
func (r Region) MarkdownWindow() Window {
	win := r.markdownWindow
	win.Total = len(strings.Split(r.markdown, "\n"))
	if r.markdown == "" {
		win.Total = 0
	}
	if r.markdownGeometry != nil {
		win.Total = r.markdownGeometry.ContentHeight
		win.Height = r.markdownGeometry.ViewportHeight
	}
	if win.Height <= 0 {
		win.Height = 20
	}
	return win
}

// ScrollOffset reports the rendered offset; a route key selects cached state
// for surfaces whose content belongs to a route rather than the region itself.
func (r Region) ScrollOffset(routeKey ...string) int {
	if r.kind == RegionMarkdown {
		return r.MarkdownWindow().Offset
	}
	if len(routeKey) > 0 {
		return r.CachedState(routeKey[0]).Window.Offset
	}
	return r.nav.Window().Offset
}

// WithViewport updates the dimensions used by this region's motion geometry.
func (r Region) WithViewport(height, scrollOff int) Region {
	r.nav = r.nav.WithViewport(height, scrollOff)
	r.markdownWindow.Height, r.markdownWindow.ScrollOff = height, max(0, scrollOff)
	if r.markdownGeometry != nil {
		geometry := *r.markdownGeometry
		geometry.ViewportHeight = height
		geometry.MaxOffset = max(0, geometry.ContentHeight-height)
		r.markdownGeometry = &geometry
	}
	return r.normalizeMarkdown()
}

func (r Region) normalizeMarkdown() Region {
	if r.kind != RegionMarkdown {
		return r
	}
	win := r.MarkdownWindow()
	limit := max(0, win.Total-win.Height)
	if r.markdownGeometry != nil {
		limit = max(0, r.markdownGeometry.MaxOffset)
	}
	win.Offset = min(max(0, win.Offset), limit)
	win.Cursor = win.Offset
	r.markdownWindow = win
	return r
}

func (r Region) markdownAt(offset int) Region {
	r.markdownWindow.Offset = offset
	return r.normalizeMarkdown()
}

func (r Region) moveMarkdown(m Motion) Region {
	win := r.MarkdownWindow()
	result := m.Apply(win)
	return r.markdownAt(result.Window.Cursor)
}

func (r Region) markdownViewport(operation, anchor string, delta int) Region {
	win := r.MarkdownWindow()
	switch operation {
	case "scroll":
		return r.markdownAt(win.Offset + delta)
	case "anchor":
		return r.markdownAt(win.AnchorViewport(anchor).Window.Offset)
	case "jump":
		return r.markdownAt(win.JumpViewport(anchor).Window.Cursor)
	}
	return r
}

func (r Region) lineBoundary(end bool) Region {
	if r.kind == RegionMarkdown {
		if end {
			return r.markdownAt(r.MarkdownWindow().Total)
		}
		return r.markdownAt(0)
	}
	r.nav = r.nav.LineBoundary(end)
	return r
}

func (r Region) moveBlock(forward bool) Region {
	if r.kind != RegionMarkdown {
		r.nav = r.nav.MoveBlock(forward)
		return r
	}
	offsets := r.markdownBlocks()
	current := r.MarkdownWindow().Offset
	if forward {
		for _, offset := range offsets {
			if offset > current {
				return r.markdownAt(offset)
			}
		}
	} else {
		for i := len(offsets) - 1; i >= 0; i-- {
			if offsets[i] < current {
				return r.markdownAt(offsets[i])
			}
		}
	}
	return r
}

func (r Region) markdownCapabilities() []Capability {
	caps := r.motionCapabilities()
	return append(caps,
		r.motionCapability("list.down", "scroll down", DirDown, UnitLine),
		r.motionCapability("list.up", "scroll up", DirUp, UnitLine),
		r.motionCapability("list.top", "document start", DirTop, UnitEdge),
		r.motionCapability("list.bottom", "document end", DirBottom, UnitEdge),
	)
}

// WithScrollGeometry applies the renderer's measured scroll extent and block
// starts without retaining the caller's mutable slice.
func (r Region) WithScrollGeometry(geometry ScrollGeometry) Region {
	if r.kind != RegionMarkdown {
		return r.WithViewport(geometry.ViewportHeight, r.nav.Window().ScrollOff)
	}
	geometry.BlockOffsets = slices.Clone(geometry.BlockOffsets)
	r.markdownGeometry = &geometry
	r.markdownWindow.Offset = geometry.Offset
	return r.normalizeMarkdown()
}

func (r Region) markdownBlocks() []int {
	if r.markdownGeometry != nil {
		return slices.Clone(r.markdownGeometry.BlockOffsets)
	}
	var offsets []int
	lines := strings.Split(r.markdown, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" && (strings.HasPrefix(line, "#") || i == 0 || strings.TrimSpace(lines[i-1]) == "") {
			offsets = append(offsets, i)
		}
	}
	return offsets
}
