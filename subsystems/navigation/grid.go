package navigation

import (
	"maps"
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

// SpatialGrid navigates the solved rectangles of one layout.
type SpatialGrid struct {
	layout     values.Layout
	candidates []string
}

func newGrid(layout values.Layout) SpatialGrid {
	return SpatialGrid{layout: layout, candidates: slices.Sorted(maps.Keys(layout.Rects()))}
}

// Neighbor finds the nearest node in dir, breaking geometric ties by node ID.
func (g SpatialGrid) Neighbor(fromID string, dir values.Dir) (string, bool) {
	return g.layout.Neighbor(fromID, dir, g.candidates)
}
