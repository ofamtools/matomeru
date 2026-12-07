// Package http carries byte-oriented JSON-RPC over the standard HTTP server.
package http

import (
	"errors"
	"io"
	"net/http"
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
