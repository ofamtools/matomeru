package reminders

import (
	"time"

	"ofam.dev/matomeru/subsystems/values"
)

// DefaultKey names the instance used by the package's storage operations.
const DefaultKey = values.DefaultKey

var instances = values.NewNamed[Reminders]("reminders", nil)

// Register installs an instance under key.
func Register(key string, inst *Reminders) *Reminders { return instances.Register(key, inst) }

// Get returns the instance under key.
func Get(key string) (*Reminders, bool) { return instances.Get(key) }

// Remove drops the instance under key.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys in order.
func Keys() []string { return instances.Keys() }

// Create stores a reminder through the default instance.
func Create(spec ReminderSpec) (Reminder, error) {
	r, err := instances.Default()
	if err != nil {
		return Reminder{}, err
	}
	return r.Create(spec)
}

// Open reads a reminder through the default instance.
func Open(ref values.Ref) (Reminder, error) {
	r, err := instances.Default()
	if err != nil {
		return Reminder{}, err
	}
	return r.Open(ref)
}

// Due reads due reminders through the default instance, or nil on failure.
func Due(now time.Time) []Reminder {
	items, _ := QueryDue(now)
	return items
}

// QueryDue reads due reminders through the default instance and reports read errors.
func QueryDue(now time.Time) ([]Reminder, error) {
	r, err := instances.Default()
	if err != nil {
		return nil, err
	}
	return r.QueryDue(now)
}
