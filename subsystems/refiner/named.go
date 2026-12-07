package refiner

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the default refiner instance.
const DefaultKey = values.DefaultKey

var instances = values.NewNamed[Refiner]("refiner", nil)

// Register installs a refiner under key.
func Register(key string, inst *Refiner) *Refiner { return instances.Register(key, inst) }

// Get returns the refiner registered under key.
func Get(key string) (*Refiner, bool) { return instances.Get(key) }

// Remove drops the instance under key.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered instance keys.
func Keys() []string { return instances.Keys() }
