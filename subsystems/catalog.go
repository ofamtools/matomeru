package subsystems

import (
	"ofam.dev/matomeru/subsystems/catalog"
	"ofam.dev/matomeru/subsystems/values"
)

// CatalogFacade is the catalog subsystem: verbs, bindings and routes by noun kind.
type CatalogFacade struct{ engine *catalog.Engine }

// NewCatalog loads the bundled verbs and routes and the default bindings.
func NewCatalog() *CatalogFacade { return &CatalogFacade{engine: catalog.MustNew()} }

// ForNoun returns one noun kind's verbs, bindings and routes.
func (c *CatalogFacade) ForNoun(kind string) values.NounProfile { return c.engine.ForNoun(kind) }

// Open returns the whole catalog.
func (c *CatalogFacade) Open() values.Catalog { return c.engine.Open() }

// Reader returns the catalog as the reader other subsystems take.
func (c *CatalogFacade) Reader() values.CatalogReader { return c.engine }
