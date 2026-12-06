package serving

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func failure(id json.RawMessage, code int, message string) *rpcResponse {
	return &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}}
}

// HandleJSON handles one JSON-RPC message or batch. Notifications yield no
// response body, so HTTP and other JSON transports can reuse this entry.
func (e *engine) HandleJSON(body []byte) []byte {
	body = bytes.TrimSpace(body)
	if !json.Valid(body) {
		return encodeResponse(failure(nil, -32700, "Parse error"))
	}
	if body[0] == '[' {
		return e.handleBatch(body)
	}
	if response := e.handleRequest(body); response != nil {
		return encodeResponse(response)
	}
	return nil
}

func (e *engine) handleBatch(body []byte) []byte {
	var batch []json.RawMessage
	if err := json.Unmarshal(body, &batch); err != nil || len(batch) == 0 {
		return encodeResponse(failure(nil, -32600, "Invalid request"))
	}
	var responses []json.RawMessage
	for _, message := range batch {
		if response := e.handleRequest(message); response != nil {
			responses = append(responses, encodeResponse(response))
		}
	}
	if len(responses) == 0 {
		return nil
	}
	encoded, _ := json.Marshal(responses)
	return encoded
}

func (e *engine) handleRequest(body []byte) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" || !validID(req.ID) {
		return failure(nil, -32600, "Invalid request")
	}
	result, err := e.dispatch(req)
	if req.ID == nil {
		return nil
	}
	return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result, Error: err}
}

func validID(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	switch raw[0] {
	case '{', '[', 't', 'f':
		return false
	default:
		return true
	}
}

func (e *engine) dispatch(req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return initialize(req.Params)
	case "ping", "notifications/initialized":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": e.listTools()}, nil
	case "tools/call":
		var p callParams
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
			return nil, &rpcError{Code: -32602, Message: "Invalid tools/call parameters"}
		}
		result, err := e.callTool(p)
		if err != nil {
			return nil, err
		}
		return result, nil
	default:
		return nil, &rpcError{Code: -32601, Message: "Method not found"}
	}
}

func initialize(params json.RawMessage) (any, *rpcError) {
	var request struct {
		Version string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(params, &request); err != nil || request.Version == "" {
		return nil, &rpcError{Code: -32602, Message: "Expected a protocolVersion"}
	}
	version := request.Version
	switch version {
	case "2024-11-05", "2025-03-26", "2025-06-18":
	default:
		version = "2025-06-18"
	}
	return map[string]any{"protocolVersion": version,
		"capabilities": map[string]any{"tools": map[string]any{}},
		"serverInfo":   map[string]any{"name": "matomeru-subsystems", "version": "1.0.0"},
	}, nil
}

func encodeResponse(response *rpcResponse) []byte {
	encoded, err := json.Marshal(response)
	if err != nil {
		encoded, _ = json.Marshal(failure(response.ID, -32603, "Internal error"))
	}
	return encoded
}

func (e *engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	response := e.HandleJSON(body)
	if len(response) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(response)
}
