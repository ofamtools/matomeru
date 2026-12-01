package setup

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
)

// Entries an earlier setup wrote for the HTTP transport carry no pane. Sync
// adds the pane header to exactly that shape and leaves every other entry
// (another URL, extra fields) as the owner has it.

// localDaemonMCPURL reports whether raw is a URL on this host's /mcp.
func localDaemonMCPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Path != "/mcp" || u.RawQuery != "" {
		return false
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// migratedJSONEntry returns the entry with the pane header added when the
// existing mtm entry has the shape setup wrote before the header existed.
func migratedJSONEntry(raw []byte, target string) (map[string]any, bool) {
	header, ok := paneHeaderValue[target]
	if !ok {
		return nil, false
	}
	var root struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if json.Unmarshal(raw, &root) != nil {
		return nil, false
	}
	entry, ok := root.MCPServers["mtm"]
	if !ok {
		return nil, false
	}
	urlKey := httpURLKey[target]
	want := 1
	if target == "claude" {
		want = 2
		if entry["type"] != "http" {
			return nil, false
		}
	}
	if u, _ := entry[urlKey].(string); len(entry) != want || !localDaemonMCPURL(u) {
		return nil, false
	}
	entry["headers"] = map[string]any{paneHeader: header}
	return entry, true
}

var oldCodexHTTPBlock = regexp.MustCompile(`(?m)^\[mcp_servers\.mtm\]\nurl = "([^"\n]*)"\n`)

// migratedCodexBlock returns the new [mcp_servers.mtm] table when the
// existing one is only a local daemon url.
func migratedCodexBlock(raw []byte) (string, bool) {
	loc := oldCodexHTTPBlock.FindSubmatchIndex(raw)
	if loc == nil {
		return "", false
	}
	rest := raw[loc[1]:]
	if len(rest) > 0 && rest[0] != '\n' && rest[0] != '[' {
		return "", false
	}
	u := string(raw[loc[2]:loc[3]])
	if !localDaemonMCPURL(u) {
		return "", false
	}
	return fmt.Sprintf("[mcp_servers.mtm]\nurl = %s\nenv_http_headers = { %s = \"MTM_PANE_ID\" }\n", strconv.Quote(u), strconv.Quote(paneHeader)), true
}
