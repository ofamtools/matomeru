package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ofam.dev/matomeru/daemon"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mdweb"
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

func TestResolveWebServePolicy(t *testing.T) {
	host, access, sortOrder, err := resolveWebServePolicy(webServeOptions{Host: "127.0.0.1"})
	if err != nil || host != "127.0.0.1" || access.AllowLAN || len(access.AllowCIDRs) != 0 || sortOrder != mdweb.DirSortName {
		t.Fatalf("default policy = (%q, %+v, %q, %v)", host, access, sortOrder, err)
	}

	// --lan with default host binds 0.0.0.0; explicit --host is preserved.
	host, access, _, err = resolveWebServePolicy(webServeOptions{Host: "127.0.0.1", HostExplicit: false, AllowLAN: true})
	if err != nil || host != "0.0.0.0" || !access.AllowLAN {
		t.Fatalf("--lan default host = (%q, %+v, %v)", host, access, err)
	}
	host, access, _, err = resolveWebServePolicy(webServeOptions{Host: "127.0.0.1", HostExplicit: true, AllowLAN: true})
	if err != nil || host != "127.0.0.1" || !access.AllowLAN {
		t.Fatalf("--lan explicit host = (%q, %+v, %v)", host, access, err)
	}

	// --allow-cidr parses CIDRs/bare IPs without changing default host.
	host, access, sortOrder, err = resolveWebServePolicy(webServeOptions{
		Host:         "0.0.0.0",
		HostExplicit: true,
		AllowCIDR:    "10.0.0.42, 192.168.50.0/24",
		DirSort:      "created-desc",
	})
	if err != nil || host != "0.0.0.0" || access.AllowLAN || len(access.AllowCIDRs) != 2 || sortOrder != mdweb.DirSortCreatedDesc {
		t.Fatalf("--allow-cidr policy = (%q, %+v, %q, %v)", host, access, sortOrder, err)
	}

	// CLI flag validation rejects invalid --allow-cidr and --sort cleanly.
	var stdout, stderr bytes.Buffer
	if code := run([]string{"web", "serve", "--allow-cidr", "not-a-cidr", t.TempDir()}, strings.NewReader(""), &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "--allow-cidr") {
		t.Fatalf("invalid --allow-cidr: code=%d stderr=%q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"web", "serve", "--sort", "bogus", t.TempDir()}, strings.NewReader(""), &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "--sort") {
		t.Fatalf("invalid --sort: code=%d stderr=%q", code, stderr.String())
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestWebServeLANOutputAndHandler(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# LAN Doc\n\nHello LAN\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "page.html"), []byte("<h1>HTML over LAN</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Verify runWebServe with --lan binds non-loopback and prints the LAN URL.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out syncBuffer
	errCh := make(chan error, 1)
	go func() {
		errCh <- runWebServe(ctx, webServeOptions{
			Target:      dir,
			Host:        "127.0.0.1",
			Port:        0,
			AllowLAN:    true,
			IndexPath:   "-",
			DirSort:     "created-desc",
			DetectLANIP: func() net.IP { return net.IPv4(10, 0, 0, 250) },
		}, &out)
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(out.String(), "lan: http://10.0.0.250:") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("runWebServe returned error: %v", err)
	}
	printed := out.String()
	if !strings.Contains(printed, "mtm web listening on http://") || !strings.Contains(printed, "lan: http://10.0.0.250:") {
		t.Fatalf("unexpected web serve output:\n%s", printed)
	}

	// Verify mdweb routes (/, /files/..., /view, /api/events SSE) work cleanly
	// over a LAN Host header from a LAN client, while rejecting public IPs.
	h := mdweb.NewHandler(mdweb.Config{RootDir: dir, IndexPath: "-", DirSort: mdweb.DirSortCreatedDesc})
	defer h.Close()
	wrapped := daemon.AccessMiddleware(h.WrapHostDispatch(h), daemon.AccessOptions{AllowLAN: true})

	for _, tc := range []struct {
		path   string
		remote string
		want   int
		substr string
	}{
		{"/", "10.0.0.50:54321", http.StatusOK, "LAN Doc"},
		{"/view?file=notes.md", "10.0.0.50:54321", http.StatusOK, "LAN Doc"},
		{"/files/", "10.0.0.50:54321", http.StatusOK, "page.html"},
		{"/files/page.html", "10.0.0.50:54321", http.StatusOK, "HTML over LAN"},
		{"/", "8.8.8.8:54321", http.StatusForbidden, ""},
		{"/files/page.html", "203.0.113.5:54321", http.StatusForbidden, ""},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://10.0.0.250:4173"+tc.path, nil)
		req.Host = "10.0.0.250:4173"
		req.RemoteAddr = tc.remote
		rec := httptest.NewRecorder()
		wrapped.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("GET %s from %s: status %d, want %d", tc.path, tc.remote, rec.Code, tc.want)
		}
		if tc.substr != "" && !strings.Contains(rec.Body.String(), tc.substr) {
			t.Errorf("GET %s from %s: body missing %q", tc.path, tc.remote, tc.substr)
		}
	}

	// SSE live reload over LAN Host header emits initial connected event.
	sseCtx, sseCancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "http://10.0.0.250:4173/api/events?file=notes.md", nil).WithContext(sseCtx)
	req.Host = "10.0.0.250:4173"
	req.RemoteAddr = "10.0.0.50:54321"
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		wrapped.ServeHTTP(rec, req)
	}()
	time.Sleep(30 * time.Millisecond)
	sseCancel()
	<-done
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/event-stream") || !strings.Contains(rec.Body.String(), "event: connected") {
		t.Errorf("SSE over LAN: status=%d ct=%q body=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
}
