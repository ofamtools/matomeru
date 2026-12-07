// Package sqlite is the records subsystem's adapter to Matomeru's SQLite
// store. The existing data contracts keep opened stores interoperable.
package sqlite

import "ofam.dev/matomeru/data"

type (
	Store         = data.Store
	Query         = data.Query
	SearchOptions = data.SearchOptions
)

// Open opens a Matomeru store at dsn.
func Open(dsn string) (*Store, error) { return data.Open(dsn) }
