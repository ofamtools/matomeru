package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWebTailscaleAccess(t *testing.T) {
	write := func(body string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if !WebTailscaleAccess(t.TempDir()) {
		t.Error("no settings.json: want the default, on")
	}
	if !WebTailscaleAccess(write(`{"web.tailscaleAccess": true}`)) {
		t.Error("true: want on")
	}
	if WebTailscaleAccess(write("{\n  // keep the web server local\n  \"web.tailscaleAccess\": false,\n}")) {
		t.Error("false: want off")
	}
}
