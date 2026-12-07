package serving

import (
	"context"
	"net"
	"net/http"

	httpdriver "ofam.dev/matomeru/ext/http"
	"ofam.dev/matomeru/subsystems/decks"
	"ofam.dev/matomeru/subsystems/values"
)

// engine handles JSON-RPC over an existing catalog and action stack.
type engine struct {
	catalog  values.CatalogReader
	actions  Actions
	records  Records
	registry Registry
	decks    *decks.Decks
}

func newEngine(catalog values.CatalogReader, actions Actions, records Records, registry Registry) *engine {
	return &engine{catalog: catalog, actions: actions, records: records, registry: registry}
}

func (e *engine) withDecks(service *decks.Decks) *engine {
	next := *e
	next.decks = service
	return &next
}

func (e *engine) mcpHandler() http.Handler { return httpdriver.JSONRPC(e.HandleJSON) }

func (e *engine) handler() http.Handler {
	rpc := e.mcpHandler()
	if e.decks != nil {
		return deckHandler(e.decks, rpc)
	}
	return rpc
}

func (e *engine) serve(ctx context.Context, listener net.Listener) error {
	return httpdriver.Serve(ctx, listener, e.handler())
}

func (e *engine) listenAndServe(addr string) error {
	return httpdriver.ListenAndServe(addr, e.handler())
}
