package ptyhost

import "ofam.dev/matomeru/internal/terminalkeys"

// Encode turns a named key into the bytes an xterm sends for it.
func Encode(key string, appCursor bool) ([]byte, bool) {
	return terminalkeys.Encode(key, appCursor)
}
