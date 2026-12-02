package harness

import "bytes"

// DefaultJSON returns the packaged harness configuration in its source format.
func DefaultJSON() []byte { return bytes.Clone(defaultsJSON) }
