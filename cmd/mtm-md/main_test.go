package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ofam.dev/matomeru/mdweb"
)

func testMarkdownFile(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "notes & details #1.md")
	if err := os.WriteFile(file, []byte("# Standalone Markdown Host\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestParseOptions(t *testing.T) {
	file := testMarkdownFile(t)
	opts, err := parseOptions([]string{"--detach", "open", file, "--addr=localhost:0", "--assets-dir", "custom assets", "--no-open"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if opts.addr != "127.0.0.1:0" || opts.assetsDir != "custom assets" || opts.viewPath != mdweb.ViewURL(basePath, file) || !opts.noOpen || !opts.detach || opts.serve {
		t.Fatalf("unexpected options: %+v", opts)
	}

	for _, args := range [][]string{
		{},
		{"open"},
		{"--serve", "--detach", file},
		{"--addr", "0.0.0.0:64777", file},
		{"--addr", "127.0.0.1:65536", file},
	} {
		if _, err := parseOptions(args, io.Discard); err == nil {
			t.Errorf("parseOptions(%q) unexpectedly succeeded", args)
		}
	}
}

func TestRunReusesStandaloneHost(t *testing.T) {
	host := newMarkdownHost("")
	t.Cleanup(host.Close)
	server := httptest.NewServer(host)
	t.Cleanup(server.Close)

	file := testMarkdownFile(t)
	want := server.URL + mdweb.ViewURL(basePath, file)
	var output bytes.Buffer
	var opened string
	err := run(t.Context(), []string{"--addr", server.Listener.Addr().String(), file}, &output, io.Discard, func(_ context.Context, target string) error {
		opened = target
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if opened != want || strings.TrimSpace(output.String()) != want {
		t.Fatalf("got URL %q and browser target %q, want %q", output.String(), opened, want)
	}
	err = run(t.Context(), []string{"--serve", "--addr", server.Listener.Addr().String()}, io.Discard, io.Discard, nil)
	if err == nil {
		t.Fatal("--serve must report that another host already owns the listener")
	}
}

func TestRunRejectsOccupiedForeignPort(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)

	var output bytes.Buffer
	err := run(t.Context(), []string{"--addr", server.Listener.Addr().String(), testMarkdownFile(t)}, &output, io.Discard, func(context.Context, string) error {
		t.Fatal("opened a browser for an unrelated server")
		return nil
	})
	if err == nil || output.Len() != 0 {
		t.Fatalf("got URL %q and error %v for an occupied port", output.String(), err)
	}
}

func TestRunServesMarkdown(t *testing.T) {
	file := testMarkdownFile(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var output bytes.Buffer
	err := run(ctx, []string{file, "--addr", "127.0.0.1:0"}, &output, io.Discard, func(_ context.Context, target string) error {
		defer stop()
		if !strings.HasSuffix(target, mdweb.ViewURL(basePath, file)) {
			t.Fatalf("unexpected browser target %q", target)
		}
		client := http.Client{Timeout: 2 * time.Second}
		response, err := client.Get(target)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "Standalone Markdown Host") {
			t.Fatalf("expected Markdown document from %q, got status %d", target, response.StatusCode)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(output.String(), "http://127.0.0.1:") {
		t.Fatalf("missing loopback URL: %q", output.String())
	}
}

func TestRunHeadless(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	var output bytes.Buffer
	err := run(ctx, []string{"--serve", "--addr", "127.0.0.1:0"}, &output, io.Discard, func(context.Context, string) error {
		t.Fatal("opened a browser in headless mode")
		return nil
	})
	if err != nil || !strings.HasSuffix(strings.TrimSpace(output.String()), basePath+"/") {
		t.Fatalf("got URL %q and error %v, want Markdown index URL", output.String(), err)
	}
}

func TestMarkdownHostUsesMemoryAndLoopback(t *testing.T) {
	host := newMarkdownHost("")
	t.Cleanup(host.Close)
	if path := host.Index().Path(); path != "" {
		t.Fatalf("standalone host index persists to %q", path)
	}

	for _, tc := range []struct {
		host   string
		status int
	}{
		{net.JoinHostPort("127.0.0.1", "64777"), http.StatusNoContent},
		{net.JoinHostPort("::1", "64777"), http.StatusNoContent},
		{"localhost:64777", http.StatusNoContent},
		{"remote.example:64777", http.StatusForbidden},
	} {
		request := httptest.NewRequest(http.MethodHead, "http://"+tc.host+identityPath, nil)
		response := httptest.NewRecorder()
		host.ServeHTTP(response, request)
		if response.Code != tc.status {
			t.Errorf("host %q returned %d, want %d", tc.host, response.Code, tc.status)
		}
	}
}
