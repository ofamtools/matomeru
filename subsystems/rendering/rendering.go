package rendering

import (
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
)

// Rendering is the rendering subsystem's entry point: Paint.
type Rendering struct {
	engine *engine
}

// New builds the rendering subsystem with the built-in surface adapters.
func New() *Rendering { return &Rendering{engine: newEngine()} }

// Paint renders tree onto target and returns the Frame with its solved Layout.
func (r *Rendering) Paint(tree viewtree.ViewTree, target values.RenderTarget) (values.Frame, error) {
	return r.engine.Paint(tree, target)
}
