package setup

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

const (
	// MCPTransportStdio configures harnesses to spawn `mtm mcp serve` per agent.
	MCPTransportStdio = "stdio"
	// MCPTransportHTTP configures harnesses to reach the daemon's shared
	// Streamable HTTP MCP endpoint.
	MCPTransportHTTP = "http"
	// DefaultMCPURL is the daemon's well-known HTTP MCP endpoint.
	DefaultMCPURL = "http://127.0.0.1:4388/mcp"
)

// mcpSpec is the desired mtm MCP server entry, rendered per harness.
type mcpSpec struct {
	transport string
	cmd       string
	url       string
}

func newMCPSpec(opts Options) (mcpSpec, error) {
	transport := strings.ToLower(strings.TrimSpace(opts.MCPTransport))
	if transport == "" {
		transport = MCPTransportStdio
	}
	spec := mcpSpec{transport: transport}
	switch transport {
	case MCPTransportStdio:
		spec.cmd = strings.TrimSpace(opts.MCPCmd)
		if spec.cmd == "" {
			spec.cmd = DefaultMCPCmd
		}
	case MCPTransportHTTP:
		spec.url = strings.TrimSpace(opts.MCPURL)
		if spec.url == "" {
			spec.url = DefaultMCPURL
		}
	default:
		return spec, fmt.Errorf("unknown MCP transport %q (want %s or %s)", opts.MCPTransport, MCPTransportStdio, MCPTransportHTTP)
	}
	return spec, nil
}

// httpURLKey names the URL field each JSON harness reads for HTTP servers.
var httpURLKey = map[string]string{
	"claude":      "url",
	"antigravity": "serverUrl",
	"gemini":      "httpUrl",
}

// paneHeader is the header the daemon's HTTP MCP reads the calling pane from
// (mcpui.HeaderPaneID). A harness expands the variable when it starts, so each
// pane's agent reaches the one shared endpoint as its own pane.
const paneHeader = "X-MTM-Pane-ID"

// paneHeaderValue is, per JSON harness, the header value that expands to
// $MTM_PANE_ID. Claude Code documents ${VAR:-default} in headers, an empty
// default outside a pane. Gemini CLI expands ${VAR} in settings.json.
// Antigravity's mcp_config.json has no documented expansion, so it has none.
var paneHeaderValue = map[string]string{
	"claude": "${MTM_PANE_ID:-}",
	"gemini": "${MTM_PANE_ID}",
}

// jsonEntry renders the mcpServers.mtm object for a JSON-configured harness.
func (s mcpSpec) jsonEntry(target string) map[string]any {
	if s.transport == MCPTransportHTTP {
		entry := map[string]any{httpURLKey[target]: s.url}
		if target == "claude" {
			entry["type"] = "http"
		}
		if header, ok := paneHeaderValue[target]; ok {
			entry["headers"] = map[string]any{paneHeader: header}
		}
		return entry
	}
	args := make([]any, len(mtmMCPArgs))
	for i, a := range mtmMCPArgs {
		args[i] = a
	}
	entry := map[string]any{"command": s.cmd, "args": args}
	if target == "claude" {
		entry["type"] = "stdio"
	}
	return entry
}

// codexBlock renders the [mcp_servers.mtm] table for ~/.codex/config.toml.
func (s mcpSpec) codexBlock() string {
	if s.transport == MCPTransportHTTP {
		// env_http_headers names the environment variable behind each header;
		// Codex omits the header when the variable is unset.
		return fmt.Sprintf("[mcp_servers.mtm]\nurl = %s\nenv_http_headers = { %s = \"MTM_PANE_ID\" }\n", strconv.Quote(s.url), strconv.Quote(paneHeader))
	}
	return formatCodexMTMMCPBlock(s.cmd)
}

func (s mcpSpec) detail() string {
	if s.transport == MCPTransportHTTP {
		return "http " + s.url
	}
	return s.cmd + " mcp serve"
}

// sameMCPEntry reports whether existing equals want after JSON normalization.
func sameMCPEntry(existing any, want map[string]any) bool {
	a, errA := json.Marshal(existing)
	b, errB := json.Marshal(want)
	if errA != nil || errB != nil {
		return false
	}
	var na, nb any
	if json.Unmarshal(a, &na) != nil || json.Unmarshal(b, &nb) != nil {
		return false
	}
	return reflect.DeepEqual(na, nb)
}
