// Package routes holds the bundled route definitions: where a record of a
// noun kind can be shown. The routes package loads them with the user's
// routes.json laid over them.
package routes

import "embed"

//go:embed *.json
var Files embed.FS
