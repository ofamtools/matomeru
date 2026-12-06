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
