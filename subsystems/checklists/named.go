package checklists

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance used by the package's storage operations.
const DefaultKey = values.DefaultKey

var instances = values.NewNamed[Checklists]("checklists", nil)

// Register installs an instance under key.
func Register(key string, inst *Checklists) *Checklists { return instances.Register(key, inst) }

// Get returns the instance under key.
func Get(key string) (*Checklists, bool) { return instances.Get(key) }

// Remove drops the instance under key.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys in order.
func Keys() []string { return instances.Keys() }

// Create starts a checklist through the default instance.
func Create(spec ChecklistSpec) (Checklist, error) {
	c, err := instances.Default()
	if err != nil {
		return Checklist{}, err
	}
	return c.Create(spec)
}

// Open loads a checklist through the default instance.
func Open(ref values.Ref) (Checklist, error) {
	c, err := instances.Default()
	if err != nil {
		return Checklist{}, err
	}
	return c.Open(ref)
}

// Query finds checklists through the default instance.
func Query(spec values.QuerySpec) (values.RecordSet, error) {
	c, err := instances.Default()
	if err != nil {
		return values.RecordSet{}, err
	}
	return c.Query(spec)
}
