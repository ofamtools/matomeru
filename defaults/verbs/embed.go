// Package verbs holds the bundled composed verbs: verb records whose
// composedOf names the verb and args they run.
package verbs

import "embed"

//go:embed *.json
var Files embed.FS
