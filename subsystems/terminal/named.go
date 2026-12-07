package terminal

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named Terminal instances of this process. The
// DefaultKey instance, unless registered, is built over the live daemon.
var instances = values.NewNamed[Terminal]("terminal", func() *Terminal { return New(NewDaemonClient("")) })

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Terminal, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *Terminal) { instances.Register(key, inst) }

// Attach is Terminal.Attach on the DefaultKey instance.
func Attach(paneID string, size values.Size) (Session, error) {
	return instances.MustDefault().Attach(paneID, size)
}

// Snapshot is Terminal.Snapshot on the DefaultKey instance.
func Snapshot(paneID string, lines int) (ScreenBuffer, error) {
	return instances.MustDefault().Snapshot(paneID, lines)
}

// Send is Terminal.Send on the DefaultKey instance.
func Send(paneID string, keys string) error { return instances.MustDefault().Send(paneID, keys) }

// Resize is Terminal.Resize on the DefaultKey instance.
func Resize(paneID string, size values.Size) error {
	return instances.MustDefault().Resize(paneID, size)
}

// Detach is Terminal.Detach on the DefaultKey instance.
func Detach(paneID string) error { return instances.MustDefault().Detach(paneID) }

// Status is Terminal.Status on the DefaultKey instance.
func Status(paneID string) (PaneStatus, error) { return instances.MustDefault().Status(paneID) }

// Attached is Terminal.Attached on the DefaultKey instance.
func Attached() []string { return instances.MustDefault().Attached() }
