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

func TestWebMDSideBySide(t *testing.T) {
	write := func(body string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if !WebMDSideBySide(t.TempDir()) {
		t.Error("no settings.json: want the default, on")
	}
	if !WebMDSideBySide(write(`{"web.md.sideBySide": true}`)) {
		t.Error("true: want on")
	}
	if WebMDSideBySide(write(`{"web.md.sideBySide": false}`)) {
		t.Error("false: want off")
	}
}

func TestWebMDSideBySideProxy(t *testing.T) {
	write := func(body string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if !WebMDSideBySideProxy(t.TempDir()) {
		t.Error("no settings.json: want the default, on")
	}
	if !WebMDSideBySideProxy(write(`{"web.md.sideBySideProxy": true}`)) {
		t.Error("true: want on")
	}
	if WebMDSideBySideProxy(write(`{"web.md.sideBySideProxy": false}`)) {
		t.Error("false: want off")
	}
}

func TestWebMDSideBySideProxySettings(t *testing.T) {
	for _, dir := range []string{"", t.TempDir()} {
		if !WebMDSideBySideProxyBar(dir) || WebMDSideBySideProxyMode(dir) != "classic" {
			t.Error("missing settings: want bar on, classic strategy")
		}
	}
	for _, tc := range []struct {
		body string
		bar  bool
		mode string
	}{
		{`{}`, true, "classic"},
		{`not json`, true, "classic"},
		{`{"web.md.sideBySideProxyBar":false,"web.md.sideBySideProxyMode":"shot"}`, false, "shot"},
		{`{"web.md.sideBySideProxyBar":true,"web.md.sideBySideProxyMode":"origin"}`, true, "origin"},
		{`{"web.md.sideBySideProxyBar":"false","web.md.sideBySideProxyMode":"bogus"}`, true, "classic"},
		{`{"web.md.sideBySideProxyMode":false}`, true, "classic"},
		{"{\n// comment\n\"web.md.sideBySideProxyMode\":\"sw\",\n}", true, "sw"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tc.body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := WebMDSideBySideProxyBar(dir); got != tc.bar {
			t.Errorf("%s: bar = %v, want %v", tc.body, got, tc.bar)
		}
		if got := WebMDSideBySideProxyMode(dir); got != tc.mode {
			t.Errorf("%s: mode = %q, want %q", tc.body, got, tc.mode)
		}
	}
	for _, mode := range []string{"classic", "static", "origin", "sub", "site", "shim", "sw", "render", "shot"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"web.md.sideBySideProxyMode":"`+mode+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := WebMDSideBySideProxyMode(dir); got != mode {
			t.Errorf("mode = %q, want %q", got, mode)
		}
	}
}
