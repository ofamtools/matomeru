package rendering

import (
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
)

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named Rendering instances of this process.
var instances = values.NewNamed[Rendering]("rendering", New)

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Rendering, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *Rendering) { instances.Register(key, inst) }

// Paint is Rendering.Paint on the DefaultKey instance.
func Paint(tree viewtree.ViewTree, target values.RenderTarget) (values.Frame, error) {
	return instances.MustDefault().Paint(tree, target)
}
