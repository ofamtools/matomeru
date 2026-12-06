// Package subsystems holds the high-level facades of the clean-room subsystems.
package subsystems

import (
	"ofam.dev/matomeru/subsystems/rendering"
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
)

// RenderingFacade is the high-level entry to the rendering subsystem.
type RenderingFacade struct {
	engine *rendering.Engine
}

// NewRendering builds a RenderingFacade with the built-in surface adapters.
func NewRendering() *RenderingFacade {
	return &RenderingFacade{engine: rendering.NewEngine()}
}

// Paint renders tree onto target and returns the Frame with its solved Layout.
func (r *RenderingFacade) Paint(tree viewtree.ViewTree, target values.RenderTarget) (values.Frame, error) {
	return r.engine.Paint(tree, target)
}
