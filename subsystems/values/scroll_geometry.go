package values

import "slices"

// ScrollGeometry is a measured scroll surface in rendered row units.
// BlockOffsets locate heading and paragraph starts in the same coordinate space.
type ScrollGeometry struct {
	ContentHeight  int
	ViewportHeight int
	Offset         int
	MaxOffset      int
	BlockOffsets   []int
}

// WithScrolls attaches measured scroll geometry as an immutable snapshot.
func (l Layout) WithScrolls(scrolls map[string]ScrollGeometry) Layout {
	l.scrolls = make(map[string]ScrollGeometry, len(scrolls))
	for id, geometry := range scrolls {
		geometry.BlockOffsets = slices.Clone(geometry.BlockOffsets)
		l.scrolls[id] = geometry
	}
	return l
}

// ScrollOf returns a copy of the measured scroll geometry for a node or region.
func (l Layout) ScrollOf(id string) (ScrollGeometry, bool) {
	geometry, ok := l.scrolls[id]
	geometry.BlockOffsets = slices.Clone(geometry.BlockOffsets)
	return geometry, ok
}
