// Package settings holds the bundled Matomeru setting definitions.
package settings

import "embed"

//go:embed *.json catalog/*.json
var Files embed.FS
