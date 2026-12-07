package navigation

import (
	"slices"

	"ofam.dev/matomeru/subsystems/values"
)

// LayerStack holds the mounted base page and its overlays in ascending Z order.
type LayerStack struct {
	layers []values.Layer
}

// Top returns the active layer or the zero Layer when the stack is empty.
func (s LayerStack) Top() values.Layer { return s.layer(s.Depth() - 1) }

// Base returns the bottom layer or the zero Layer when the stack is empty.
func (s LayerStack) Base() values.Layer { return s.layer(0) }

// HasOverlay reports whether a layer sits above the base.
func (s LayerStack) HasOverlay() bool { return s.Depth() > 1 }

// Depth is the number of mounted layers, including the base.
func (s LayerStack) Depth() int { return len(s.layers) }

// Push mounts p above the current layers as a new top layer.
func (s LayerStack) Push(p values.Page) LayerStack {
	s.layers = append(s.Layers(), values.NewLayer(s.Depth(), withDefaultFocus(p)))
	return s
}

// Pop removes the top overlay, retaining the base when no overlay is open.
func (s LayerStack) Pop() LayerStack {
	if s.HasOverlay() {
		s.layers = s.layers[:s.Depth()-1]
	}
	return s
}

// OpenTab mounts p as the new base and closes the prior base's overlays.
func (s LayerStack) OpenTab(p values.Page) LayerStack {
	s.layers = []values.Layer{values.NewLayer(0, withDefaultFocus(p))}
	return s
}

// Layers returns a copy of the layers in Z order.
func (s LayerStack) Layers() []values.Layer { return slices.Clone(s.layers) }

func (s LayerStack) layer(index int) values.Layer {
	if index < 0 || index >= s.Depth() {
		return values.Layer{}
	}
	return s.layers[index]
}

func withDefaultFocus(p values.Page) values.Page {
	if region, ok := p.FocusedRegion(); ok && p.FocusID() == "" {
		return p.Focus(region.ID())
	}
	return p
}
