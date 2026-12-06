package ui

import (
	"ofam.dev/matomeru/subsystems/values"
	"ofam.dev/matomeru/subsystems/viewtree"
)

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named UI instances of this process.
var instances = values.NewNamed[UI]("ui", nil)

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*UI, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *UI) { instances.Register(key, inst) }

// Open is UI.Open on the DefaultKey instance.
func Open(route values.Route) (values.Page, error) {
	u, err := instances.Default()
	if err != nil {
		return values.Page{}, err
	}
	return u.Open(route)
}

// Mount is UI.Mount on the DefaultKey instance.
func Mount(base values.Page) (values.Screen, error) {
	u, err := instances.Default()
	if err != nil {
		return values.Screen{}, err
	}
	return u.Mount(base), nil
}

// Project is UI.Project on the DefaultKey instance.
func Project(screen values.Screen) (viewtree.ViewTree, error) {
	u, err := instances.Default()
	if err != nil {
		return viewtree.ViewTree{}, err
	}
	return u.Project(screen), nil
}
