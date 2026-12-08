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

// SetWebMDSideBySide is the settings.json key for the Markdown web view's
// side-by-side comparison: link and table-column checkboxes and the iframe
// lightbox they open. It defaults to true; false serves pages without it. It
// is read when the web server starts.
const SetWebMDSideBySide = "web.md.sideBySide"

// WebMDSideBySide reads SetWebMDSideBySide from dir's settings.json, with the
// same fallbacks as WebTailscaleAccess: anything but a boolean gives true.
func WebMDSideBySide(dir string) bool {
	return settingBool(dir, SetWebMDSideBySide, true)
}

// SetWebMDSideBySideProxy is the settings.json key for loading external
// http(s) links in side-by-side frames through the web server's same-origin
// /proxy route. It defaults to true; false frames them directly. It is read
// when the web server starts.
const SetWebMDSideBySideProxy = "web.md.sideBySideProxy"

// WebMDSideBySideProxy reads SetWebMDSideBySideProxy from dir's settings.json,
// with the same fallbacks as WebTailscaleAccess.
func WebMDSideBySideProxy(dir string) bool {
	return settingBool(dir, SetWebMDSideBySideProxy, true)
}

// SetWebMDSideBySideProxyBar controls strategy controls on both web surfaces.
const SetWebMDSideBySideProxyBar = "web.md.sideBySideProxyBar"

// SetWebMDSideBySideProxyMode selects the default web proxy strategy.
const SetWebMDSideBySideProxyMode = "web.md.sideBySideProxyMode"

// WebMDSideBySideProxyBar defaults to showing strategy controls.
func WebMDSideBySideProxyBar(dir string) bool {
	return settingBool(dir, SetWebMDSideBySideProxyBar, true)
}

// WebMDSideBySideProxyMode returns a supported strategy, or classic.
func WebMDSideBySideProxyMode(dir string) string {
	mode, _ := settingValue(dir, SetWebMDSideBySideProxyMode).(string)
	switch mode {
	case "classic", "static", "origin", "sub", "site", "shim", "sw", "render", "shot":
		return mode
	default:
		return "classic"
	}
}

// settingBool reads one boolean key of dir's settings.json, or def.
func settingBool(dir, key string, def bool) bool {
	if b, ok := settingValue(dir, key).(bool); ok {
		return b
	}
	return def
}

func settingValue(dir, key string) any {
	if dir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(oconfig.StripJSONC(raw), &m); err != nil {
		return nil
	}
	return m[key]
}
