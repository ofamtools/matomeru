// Package http carries byte-oriented JSON-RPC over the standard HTTP server.
package http

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

// JSONRPC turns a JSON message handler into a POST transport. An empty
// response means the message was a notification.
func JSONRPC(handle func([]byte) []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "Use POST for JSON-RPC requests", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "Unable to read the request body", http.StatusBadRequest)
			return
		}
		response := handle(body)
		if len(response) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(response)
	})
}

// ListenAndServe listens at addr and serves handler until the server stops.
func ListenAndServe(addr string, handler http.Handler) error {
	err := http.ListenAndServe(addr, handler)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Serve runs a server on an already-bound listener until ctx is canceled or
// the listener fails. Shutdown gives requests already in flight time to finish.
func Serve(ctx context.Context, listener net.Listener, handler http.Handler) error {
	server := &http.Server{Handler: handler}
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
		}
	})
	defer func() {
		if !stop() {
			<-stopped
		}
	}()
	err := server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
