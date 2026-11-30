package config

import (
	"encoding/json"
	"os"
	"path/filepath"

	oconfig "ofam.dev/ochazuke/config"
)

// SetWebTailscaleAccess is the settings.json key that lets Tailscale peers
// reach the daemon's web routes (/md/, /files/). It defaults to true; set it
// to false to keep the web server on loopback only. /mcp is loopback-only
// either way.
const SetWebTailscaleAccess = "web.tailscaleAccess"

// WebTailscaleAccess reads SetWebTailscaleAccess from dir's settings.json.
// A missing file, a file that does not parse, a missing key and a value that
// is not a boolean all give the default, true.
func WebTailscaleAccess(dir string) bool {
	return settingBool(dir, SetWebTailscaleAccess, true)
}

// settingBool reads one boolean key of dir's settings.json, or def.
func settingBool(dir, key string, def bool) bool {
	if dir == "" {
		return def
	}
	raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return def
	}
	var m map[string]any
	if err := json.Unmarshal(oconfig.StripJSONC(raw), &m); err != nil {
		return def
	}
	if b, ok := m[key].(bool); ok {
		return b
	}
	return def
}
