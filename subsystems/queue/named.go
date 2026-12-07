package queue

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance used by the package storage shortcuts.
const DefaultKey = values.DefaultKey

var instances = values.NewNamed[Queue]("queue", nil)

// Register installs an instance under key.
func Register(key string, inst *Queue) *Queue { return instances.Register(key, inst) }

// Get returns the instance registered under key.
func Get(key string) (*Queue, bool) { return instances.Get(key) }

// Remove drops the instance registered under key.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists instance keys in sorted order.
func Keys() []string { return instances.Keys() }

// Create stores a named queue through the default instance.
func Create(spec QueueSpec) (WorkQueue, error) {
	q, err := instances.Default()
	if err != nil {
		return WorkQueue{}, err
	}
	return q.Create(spec)
}

// Open loads a work queue through the default instance.
func Open(ref values.Ref) (WorkQueue, error) {
	q, err := instances.Default()
	if err != nil {
		return WorkQueue{}, err
	}
	return q.Open(ref)
}

// Enqueue adds pending work through the default instance.
func Enqueue(ref values.Ref, spec ItemSpec) (Item, error) {
	q, err := instances.Default()
	if err != nil {
		return Item{}, err
	}
	return q.Enqueue(ref, spec)
}
