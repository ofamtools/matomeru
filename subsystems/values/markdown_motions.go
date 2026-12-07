package values

import "strings"

// MarkdownWindow describes this region's immutable source-line viewport.
func (r Region) MarkdownWindow() Window {
	win := r.markdownWindow
	win.Total = len(strings.Split(r.markdown, "\n"))
	if r.markdown == "" {
		win.Total = 0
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
	return r.normalizeMarkdown()
}

func (r Region) normalizeMarkdown() Region {
	if r.kind != RegionMarkdown {
		return r
	}
	win := r.MarkdownWindow()
	win.Offset = min(max(0, win.Offset), max(0, win.Total-win.Height))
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
	lines := strings.Split(r.markdown, "\n")
	step := -1
	if forward {
		step = 1
	}
	for i := r.MarkdownWindow().Offset + step; i >= 0 && i < len(lines); i += step {
		line := strings.TrimSpace(lines[i])
		if line != "" && (strings.HasPrefix(line, "#") || i == 0 || strings.TrimSpace(lines[i-1]) == "") {
			return r.markdownAt(i)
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
