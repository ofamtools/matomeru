package values

// Viewport is the surface's cursor and visible range in its own row geometry.
func (r Region) Viewport() Window {
	if r.kind == RegionMarkdown {
		return r.MarkdownWindow()
	}
	return r.nav.Window()
}

// Reflow ingests the shared renderer's measurements. Changes to the viewport
// require the caller to project again so the returned frame matches its state.
func (r Region) Reflow(layout Layout) (Region, bool) {
	before := r.Viewport()
	if geometry, ok := layout.ScrollOf(r.ID()); ok && geometry.ViewportHeight > 0 {
		r = r.WithScrollGeometry(geometry)
	} else if rect, ok := layout.RectOf(r.ID()); ok && rect.H > 0 {
		r = r.WithViewport(rect.H, r.nav.Window().ScrollOff)
	}
	return r, r.Viewport() != before
}
