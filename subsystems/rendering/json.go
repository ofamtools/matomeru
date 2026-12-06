package rendering

import (
	"encoding/json"

	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// Document is the JSON surface: the tree, its focus and the solved layout.
type Document struct {
	Surface values.Surface      `json:"surface"`
	Theme   string              `json:"theme"`
	Size    values.Size         `json:"size"`
	FocusID string              `json:"focusId"`
	Root    ui.ViewNode         `json:"root"`
	Layout  map[string]RectJSON `json:"layout"`
}

// RectJSON is one solved rectangle in the JSON surface.
type RectJSON struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func paintJSON(p Painted) ([]byte, error) {
	rects := make(map[string]RectJSON, len(p.Layout.Rects()))
	for id, r := range p.Layout.Rects() {
		rects[id] = RectJSON{X: r.X, Y: r.Y, W: r.W, H: r.H}
	}
	return json.MarshalIndent(Document{
		Surface: values.SurfaceJSON,
		Theme:   p.Theme.Name,
		Size:    p.Size,
		FocusID: p.Tree.FocusID(),
		Root:    p.Tree.Root(),
		Layout:  rects,
	}, "", "  ")
}
