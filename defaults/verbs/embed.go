// Package verbs holds the bundled verb records, including composed verbs.
package verbs

import "embed"

//go:embed *.json catalog/*.json
var Files embed.FS
