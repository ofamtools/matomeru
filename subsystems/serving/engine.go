package serving

import (
	"net/http"

	httpdriver "ofam.dev/matomeru/ext/http"
	"ofam.dev/matomeru/subsystems/values"
)

// engine handles JSON-RPC over an existing catalog and action stack.
type engine struct {
	catalog  values.CatalogReader
	actions  Actions
	records  Records
	registry Registry
}

func newEngine(catalog values.CatalogReader, actions Actions, records Records, registry Registry) *engine {
	return &engine{catalog: catalog, actions: actions, records: records, registry: registry}
}

func (e *engine) handler() http.Handler { return httpdriver.JSONRPC(e.HandleJSON) }

func (e *engine) listenAndServe(addr string) error {
	return httpdriver.ListenAndServe(addr, e.handler())
}
