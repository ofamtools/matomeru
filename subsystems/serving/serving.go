// Package serving is the clean-room serving subsystem: it projects the live
// catalog as MCP tools over JSON-RPC and invokes them with the ordinary
// action evaluator and executor, so a tool call and a key press run the same
// verbs over the same records and registry.
package serving

import (
	"context"
	"net"
	"net/http"

	"ofam.dev/matomeru/subsystems/decks"

	"ofam.dev/matomeru/subsystems/values"
)

// Actions is the action stack a tool call runs through.
type Actions interface {
	Evaluate(values.InputEvent, values.Screen) values.Evaluation
	Execute(values.Evaluation) values.ActionRun
}

// Records loads the stored record a tool call names as its context.
type Records interface {
	Load(values.Ref) (values.Record, error)
}

// Registry finds the live instance a tool call names as its context.
type Registry interface {
	Get(values.Ref) (values.Instance, bool)
}

// Serving is the serving subsystem's entry point: JSON-RPC (MCP) over one
// already-wired catalog, action stack, record store and registry.
type Serving struct {
	engine *engine
}

// New returns the serving subsystem over the given catalog, actions, records
// and registry: the very instances the terminal UI runs on.
func New(catalog values.CatalogReader, actions Actions, records Records, registry Registry) *Serving {
	return &Serving{engine: newEngine(catalog, actions, records, registry)}
}

// WithDecks returns a server that hosts the supplied deck service alongside MCP.
func (s *Serving) WithDecks(service *decks.Decks) *Serving {
	return &Serving{engine: s.engine.withDecks(service)}
}

// Handler returns the configured HTTP routes, including the JSON-RPC transport.
func (s *Serving) Handler() http.Handler { return s.engine.handler() }

// ListenAndServe serves the configured HTTP routes until the server stops.
func (s *Serving) ListenAndServe(addr string) error {
	return s.engine.listenAndServe(addr)
}

// Serve serves the configured routes and shuts down when ctx is canceled.
func (s *Serving) Serve(ctx context.Context, listener net.Listener) error {
	return s.engine.serve(ctx, listener)
}

// HandleJSON handles one JSON-RPC message or batch and returns the response
// body (nil for notifications), for any transport that carries JSON.
func (s *Serving) HandleJSON(message []byte) []byte { return s.engine.HandleJSON(message) }
