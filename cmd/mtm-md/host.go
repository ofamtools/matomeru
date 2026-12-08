package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ofam.dev/matomeru/mdweb"
)

const (
	basePath     = "/md"
	identityPath = basePath + "/.well-known/mtm-md"
	identityKey  = "X-Mtm-Md"
)

func isLoopbackHost(host string) bool {
	return strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") || net.ParseIP(host).IsLoopback()
}

func loopbackAddr(raw string) (string, error) {
	host, port, err := net.SplitHostPort(raw)
	if err != nil || !isLoopbackHost(host) {
		return "", fmt.Errorf("--addr must be a loopback host and port, got %q", raw)
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return "", fmt.Errorf("--addr must have a numeric port, got %q", raw)
	}
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.FormatUint(number, 10)), nil
}

type markdownHost struct {
	*mdweb.Handler
}

func newMarkdownHost(assetsDir string) *markdownHost {
	return &markdownHost{mdweb.NewHandler(mdweb.Config{
		BasePath:          basePath,
		AllowAnyLocalFile: true,
		IndexPath:         "memory",
		AssetsDir:         assetsDir,
	})}
}

func (h *markdownHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.WrapHostDispatch(http.HandlerFunc(h.serveLoopback)).ServeHTTP(w, r)
}

func (h *markdownHost) serveLoopback(w http.ResponseWriter, r *http.Request) {
	name := r.Host
	if host, _, err := net.SplitHostPort(r.Host); err == nil {
		name = host
	}
	if !isLoopbackHost(strings.Trim(name, "[]")) {
		http.Error(w, "mtm-md serves loopback hosts only", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodHead && r.URL.Path == identityPath {
		w.Header().Set(identityKey, "1")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h.Handler.ServeHTTP(w, r)
}

func hostListening(ctx context.Context, addr string) bool {
	client := http.Client{
		Timeout: 750 * time.Millisecond,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, "http://"+addr+identityPath, nil)
	if err != nil {
		return false
	}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusNoContent && response.Header.Get(identityKey) == "1"
}

func serveHost(ctx context.Context, listener net.Listener, assetsDir string, publish func(addr string) error) error {
	host := newMarkdownHost(assetsDir)
	defer host.Close()
	requests, cancelRequests := context.WithCancel(ctx)
	server := &http.Server{
		Handler:           host,
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return requests },
	}
	defer func() {
		cancelRequests()
		shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
		}
	}()

	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	if err := publish(listener.Addr().String()); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
