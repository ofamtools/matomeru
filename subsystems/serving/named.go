package serving

import (
	"net/http"

	"ofam.dev/matomeru/subsystems/values"
)

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named Serving instances of this process.
var instances = values.NewNamed[Serving]("serving", nil)

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Serving, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *Serving) { instances.Register(key, inst) }

// Handler is Serving.Handler on the DefaultKey instance.
func Handler() (http.Handler, error) {
	s, err := instances.Default()
	if err != nil {
		return nil, err
	}
	return s.Handler(), nil
}

// HandleJSON is Serving.HandleJSON on the DefaultKey instance.
func HandleJSON(message []byte) ([]byte, error) {
	s, err := instances.Default()
	if err != nil {
		return nil, err
	}
	return s.HandleJSON(message), nil
}
