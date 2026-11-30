package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/data"
)

func TestWebURLCommand(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "mtm-web-*")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "mtm.sock")
	dbPath := filepath.Join(dir, "mtm.db")
	store, err := data.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	srv, err := daemon.New(daemon.Config{
		SocketPath:        sock,
		MCPAddr:           "127.0.0.1:0",
		Store:             store,
		SchedulerInterval: -1,
	})
	if err != nil {
		t.Fatalf("new daemon: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	mdPath := filepath.Join(dir, "plan.md")
	if err := os.WriteFile(mdPath, []byte("# Plan\n\n- [ ] Ready\n"), 0o644); err != nil {
		t.Fatalf("write md: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"web", "url", mdPath, "--socket", sock, "--json"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("mtm web url exited %d: stderr=%s", code, stderr.String())
	}
	var out struct {
		URL  string `json:"url"`
		File string `json:"file"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal output %q: %v", stdout.String(), err)
	}
	if !strings.HasPrefix(out.URL, srv.MCPURL()+"/md/view?file=") {
		t.Fatalf("unexpected url %q (daemon base %q)", out.URL, srv.MCPURL())
	}
	if out.File != mdPath {
		t.Fatalf("file = %q, want %q", out.File, mdPath)
	}

	// Any other file goes to the file server, a directory to its browser.
	htmlPath := filepath.Join(dir, "page.html")
	if err := os.WriteFile(htmlPath, []byte("<h1>hi</h1>"), 0o644); err != nil {
		t.Fatalf("write html: %v", err)
	}
	for arg, want := range map[string]string{
		htmlPath: srv.MCPURL() + "/md/files" + htmlPath,
		dir:      srv.MCPURL() + "/md/files" + dir + "/",
	} {
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"web", "url", arg, "--socket", sock}, strings.NewReader(""), &stdout, &stderr); code != 0 {
			t.Fatalf("mtm web url %s exited %d: stderr=%s", arg, code, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != want {
			t.Errorf("mtm web url %s = %q, want %q", arg, got, want)
		}
	}

	// --tailscale fails clearly while the daemon has no Tailscale listener.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"web", "url", htmlPath, "--tailscale", "--socket", sock}, strings.NewReader(""), &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "Tailscale") {
		t.Fatalf("mtm web url --tailscale: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestWebURLTailscale(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "mtm-web-ts-*")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "mtm.sock")
	store, err := data.Open(filepath.Join(dir, "mtm.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()
	srv, err := daemon.New(daemon.Config{
		SocketPath:        sock,
		MCPAddr:           "127.0.0.1:0",
		Store:             store,
		SchedulerInterval: -1,
		TailscaleAccess:   true,
		DetectTailscaleIP: func() net.IP { return net.IPv4(127, 0, 0, 1) },
	})
	if err != nil {
		t.Fatalf("new daemon: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	var stdout, stderr bytes.Buffer
	if code := run([]string{"web", "url", dir, "--tailscale", "--socket", sock}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("mtm web url --tailscale exited %d: stderr=%s", code, stderr.String())
	}
	if got, want := strings.TrimSpace(stdout.String()), srv.TailscaleURL()+"/md/files"+dir+"/"; got != want {
		t.Errorf("mtm web url --tailscale = %q, want %q", got, want)
	}
}
