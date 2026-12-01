// Package catalogs holds the bundled catalogs: the verbs of the nouns mtm
// serves from its own record sources (harness, ...), in the extension
// catalog format. Each mounts like an extension's catalog, with {{binary}}
// standing for the running mtm, so its verbs are mtm CLI commands.
package catalogs

import "embed"

//go:embed *.json
var Files embed.FS
