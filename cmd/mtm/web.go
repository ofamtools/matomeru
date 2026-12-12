package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"ofam.dev/matomeru/app"
	"ofam.dev/matomeru/daemon"
	iconfig "ofam.dev/matomeru/internal/config"
	"ofam.dev/matomeru/mdweb"
	"ofam.dev/ochazuke/config"
	"ofam.dev/oden"
)

func mtmWebCommand() oden.Command {
	socketParam := oden.Parameter{
		Name:        "socket",
		Type:        "string",
		Description: "Unix domain socket path (default: $MTM_SOCKET or ~/.local/share/matomeru/mtm.sock)",
	}
	serveParams := []oden.Parameter{
		{Name: "host", Type: "string", Default: "127.0.0.1", Description: "Bind host address"},
		{Name: "port", Type: "int", Default: "4173", Description: "TCP port (0 picks an available port)"},
		{Name: "open", Type: "bool", Description: "Open the rendered page in the default browser"},
		{Name: "index", Type: "string", Description: "Persistent index JSON file path (default: ~/.local/share/matomeru/mdweb-index.json)"},
		{Name: "tailscale", Type: "bool", Description: "Also listen on this host's Tailscale address, for Tailscale peers only"},
		{Name: "lan", Type: "bool", Description: "Allow private LAN clients (RFC1918/ULA/link-local); binds 0.0.0.0 when --host is omitted"},
		{Name: "allow-cidr", Type: "string", Description: "Comma-separated client IPs or CIDRs to allow (e.g. 10.0.0.42,10.0.0.0/24)"},
		{Name: "sort", Type: "string", Default: "name", Description: "Directory listing sort order (name, created-desc, modified-desc)"},
	}
	tailscaleParam := oden.Parameter{Name: "tailscale", Type: "bool", Description: "Use the daemon's Tailscale URL, reachable from Tailscale peers"}
	openParams := []oden.Parameter{
		socketParam,
		tailscaleParam,
		{Name: "no-open", Type: "bool", Description: "Print the URL without launching the browser"},
		{Name: "json", Type: "bool", Description: "Output JSON"},
	}
	urlParams := []oden.Parameter{
		socketParam,
		tailscaleParam,
		{Name: "json", Type: "bool", Description: "Output JSON"},
	}
	actionsParams := []oden.Parameter{
		socketParam,
		{Name: "file", Type: "string", Description: "Filter action events to a specific file path"},
	}

	serveHandle := func(usage string) func(*oden.Ctx) error {
		return func(c *oden.Ctx) error {
			p, err := c.Parse(serveParams)
			if err != nil {
				return err
			}
			pos := p.Positional()
			if len(pos) > 1 {
				return errors.New("usage: " + usage)
			}
			target := "."
			if len(pos) == 1 {
				target = pos[0]
			}
			return runWebServe(c.Context, webServeOptions{
				Target:       target,
				Host:         p.String("host"),
				HostExplicit: p.Has("host"),
				Port:         p.Int("port"),
				OpenBrowser:  p.Bool("open"),
				Tailscale:    p.Bool("tailscale"),
				AllowLAN:     p.Bool("lan"),
				AllowCIDR:    p.String("allow-cidr"),
				IndexPath:    p.String("index"),
				DirSort:      p.String("sort"),
			}, c.Stdout)
		}
	}

	return oden.Command{
		Name:       "web",
		Summary:    "serve or open Markdown, Mermaid and any other local file or directory in the browser",
		Usage:      "[PATH] [--port PORT] [--host ADDR] [--tailscale] [--lan] [--allow-cidr CIDRS] [--sort ORDER] [--open] | open <PATH> | url <PATH> | actions [--file PATH]",
		Category:   "Daemon",
		Parameters: serveParams,
		Handle:     serveHandle("mtm web [PATH] [--port PORT] [--host ADDR] [--tailscale] [--lan] [--allow-cidr CIDRS] [--sort ORDER] [--open]"),
		Children: []oden.Command{
			{
				Name:       "serve",
				Summary:    "run a standalone interactive Markdown HTML server for a file or directory",
				Usage:      "[PATH] [--port PORT] [--host ADDR] [--tailscale] [--lan] [--allow-cidr CIDRS] [--sort ORDER] [--open] [--index PATH]",
				Parameters: serveParams,
				Handle:     serveHandle("mtm web serve [PATH] [--port PORT] [--host ADDR] [--tailscale] [--lan] [--allow-cidr CIDRS] [--sort ORDER] [--open] [--index PATH]"),
			},
			{
				Name:       "open",
				Summary:    "open a local file or directory via the running mtm daemon",
				Usage:      "<PATH> [--tailscale] [--socket PATH] [--no-open] [--json]",
				Parameters: openParams,
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(openParams)
					if err != nil {
						return err
					}
					pos := p.Positional()
					if len(pos) != 1 {
						return errors.New("usage: mtm web open <PATH> [--tailscale] [--socket PATH] [--no-open] [--json]")
					}
					viewURL, absPath, err := resolveDaemonWebURL(c.Context, p.String("socket"), pos[0], p.Bool("tailscale"))
					if err != nil {
						return err
					}
					opened := false
					if !p.Bool("no-open") {
						if err := openBrowserURL(viewURL); err != nil {
							return fmt.Errorf("open browser for %s: %w", viewURL, err)
						}
						opened = true
					}
					if p.Bool("json") || p.Format() == "json" {
						return printJSON(c.Stdout, map[string]any{
							"url":    viewURL,
							"file":   absPath,
							"opened": opened,
						})
					}
					_, err = fmt.Fprintln(c.Stdout, viewURL)
					return err
				},
			},
			{
				Name:       "url",
				Summary:    "print the running mtm daemon URL for a local file or directory",
				Usage:      "<PATH> [--tailscale] [--socket PATH] [--json]",
				Parameters: urlParams,
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(urlParams)
					if err != nil {
						return err
					}
					pos := p.Positional()
					if len(pos) != 1 {
						return errors.New("usage: mtm web url <PATH> [--tailscale] [--socket PATH] [--json]")
					}
					viewURL, absPath, err := resolveDaemonWebURL(c.Context, p.String("socket"), pos[0], p.Bool("tailscale"))
					if err != nil {
						return err
					}
					if p.Bool("json") || p.Format() == "json" {
						return printJSON(c.Stdout, map[string]any{
							"url":  viewURL,
							"file": absPath,
						})
					}
					_, err = fmt.Fprintln(c.Stdout, viewURL)
					return err
				},
			},
			{
				Name:       "actions",
				Summary:    "stream live user action events from the running mtm daemon as JSON lines",
				Usage:      "[--file PATH] [--socket PATH]",
				Parameters: actionsParams,
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(actionsParams)
					if err != nil {
						return err
					}
					if len(p.Positional()) != 0 {
						return errors.New("usage: mtm web actions [--file PATH] [--socket PATH]")
					}
					return streamDaemonWebActions(c.Context, p.String("socket"), p.String("file"), c.Stdout)
				},
			},
		},
	}
}

type webServeOptions struct {
	Target       string
	Host         string
	HostExplicit bool
	Port         int
	OpenBrowser  bool
	Tailscale    bool
	AllowLAN     bool
	AllowCIDR    string
	IndexPath    string
	DirSort      string
	DetectLANIP  func() net.IP
}

func resolveWebServePolicy(opts webServeOptions) (string, daemon.AccessOptions, string, error) {
	cidrs, err := daemon.ParseAllowCIDRs(opts.AllowCIDR)
	if err != nil {
		return "", daemon.AccessOptions{}, "", fmt.Errorf("--allow-cidr: %w", err)
	}
	dirSort, err := mdweb.ParseDirSort(opts.DirSort)
	if err != nil {
		return "", daemon.AccessOptions{}, "", fmt.Errorf("--sort: %w", err)
	}
	host := strings.TrimSpace(opts.Host)
	if opts.AllowLAN && !opts.HostExplicit {
		host = "0.0.0.0"
	} else if host == "" {
		host = "127.0.0.1"
	}
	return host, daemon.AccessOptions{AllowLAN: opts.AllowLAN, AllowCIDRs: cidrs}, dirSort, nil
}

func webServeLANURL(lnAddr net.Addr, viewPath string, access daemon.AccessOptions, detectLAN func() net.IP) string {
	if !access.AllowLAN && len(access.AllowCIDRs) == 0 {
		return ""
	}
	tcpAddr, ok := lnAddr.(*net.TCPAddr)
	if !ok {
		return ""
	}
	if tcpAddr.IP != nil && tcpAddr.IP.IsLoopback() {
		return ""
	}
	ip := tcpAddr.IP
	if ip == nil || ip.IsUnspecified() {
		if detectLAN == nil {
			detectLAN = daemon.DetectLANIP
		}
		ip = detectLAN()
		if ip == nil {
			return ""
		}
	}
	return "http://" + net.JoinHostPort(ip.String(), strconv.Itoa(tcpAddr.Port)) + viewPath
}

func runWebServe(ctx context.Context, opts webServeOptions, stdout interface{ Write([]byte) (int, error) }) error {
	host, access, dirSort, err := resolveWebServePolicy(opts)
	if err != nil {
		return err
	}
	absTarget, err := filepath.Abs(opts.Target)
	if err != nil {
		return fmt.Errorf("resolve path %q: %w", opts.Target, err)
	}
	st, err := os.Stat(absTarget)
	if err != nil {
		return fmt.Errorf("stat %q: %w", absTarget, err)
	}
	cfg := mdweb.Config{
		RootDir:                   absTarget,
		IndexPath:                 opts.IndexPath,
		DirSort:                   dirSort,
		DisableSideBySide:         !iconfig.WebMDSideBySide(configDir()),
		DisableSideBySideProxy:    !iconfig.WebMDSideBySideProxy(configDir()),
		DisableSideBySideProxyBar: !iconfig.WebMDSideBySideProxyBar(configDir()),
		SideBySideProxyMode:       iconfig.WebMDSideBySideProxyMode(configDir()),
	}
	if webMDAutoRefresh(configDir()) {
		cfg.IndexRefreshInterval = mdweb.DefaultIndexRefreshInterval
	}
	if !st.IsDir() {
		cfg.RootDir = filepath.Dir(absTarget)
		cfg.DefaultFile = filepath.Base(absTarget)
	}
	h := mdweb.NewHandler(cfg)
	defer h.Close()

	addr := net.JoinHostPort(host, strconv.Itoa(opts.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	listeners := []net.Listener{ln}
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()

	viewPath := "/"
	if !st.IsDir() {
		// A file the viewer does not render is opened from the file server.
		if u := mdweb.PathURL("", cfg.DefaultFile, false); strings.HasPrefix(u, "/files/") {
			viewPath = u
		}
	}
	viewURL := "http://" + ln.Addr().String() + viewPath
	_, _ = fmt.Fprintf(stdout, "mtm web listening on %s\nserving: %s\n", viewURL, absTarget)
	if lanURL := webServeLANURL(ln.Addr(), viewPath, access, opts.DetectLANIP); lanURL != "" {
		_, _ = fmt.Fprintf(stdout, "lan: %s\n", lanURL)
	}
	if opts.Tailscale {
		ip := daemon.DetectTailscaleIP()
		if ip == nil {
			return errors.New("--tailscale: this host has no Tailscale address (is Tailscale connected?)")
		}
		tsAddr := net.JoinHostPort(ip.String(), strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
		tsLn, err := net.Listen("tcp", tsAddr)
		if err != nil {
			return fmt.Errorf("listen %s: %w", tsAddr, err)
		}
		listeners = append(listeners, tsLn)
		_, _ = fmt.Fprintf(stdout, "tailscale: http://%s/\n", tsLn.Addr().String())
	}
	if opts.OpenBrowser {
		browserURL := viewURL
		if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok && tcpAddr.IP != nil && tcpAddr.IP.IsUnspecified() {
			browserURL = "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(tcpAddr.Port)) + viewPath
		}
		_ = openBrowserURL(browserURL)
	}

	// Default policy serves only this host and Tailscale peers; --lan and
	// --allow-cidr opt in additional client subnets explicitly.
	srv := &http.Server{Handler: daemon.AccessMiddleware(h.WrapHostDispatch(h), access)}
	errCh := make(chan error, len(listeners))
	for _, l := range listeners {
		go func() { errCh <- srv.Serve(l) }()
	}

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func webMDAutoRefresh(cfgDir string) bool {
	if cfgDir == "" {
		return true
	}
	raw, err := os.ReadFile(filepath.Join(cfgDir, "settings.json"))
	if err != nil {
		return true
	}
	settings, err := config.LoadSettings(raw, app.DefaultSettings())
	return err != nil || settings.Bool(app.SetWebMDAutoRefresh, true)
}

// resolveDaemonWebURL returns the running daemon's URL for a local path: the
// viewer for a Markdown or Mermaid file, the file server for any other file,
// the directory browser for a directory. With tailscale it is built on the
// daemon's Tailscale URL instead of the loopback one.
func resolveDaemonWebURL(ctx context.Context, socketFlag, pathArg string, tailscale bool) (string, string, error) {
	absPath, err := filepath.Abs(pathArg)
	if err != nil {
		return "", "", fmt.Errorf("resolve path %q: %w", pathArg, err)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return "", "", fmt.Errorf("stat %q: %w", absPath, err)
	}
	sock := daemon.ResolveSocketPath(socketFlag)
	st, err := daemon.NewClient(sock).Status(ctx)
	if err != nil {
		return "", "", fmt.Errorf("mtm daemon not running on %s (start `mtm` or run `mtm web %s`): %w", sock, pathArg, err)
	}
	if st.MCPURL == "" {
		return "", "", errors.New("mtm daemon HTTP server is disabled")
	}
	base := st.MCPURL
	if tailscale {
		if st.TailscaleURL == "" {
			return "", "", errors.New(`the mtm daemon has no Tailscale web listener: this host had no Tailscale address when the daemon started, or settings.json sets "web.tailscaleAccess": false (connect Tailscale, then run ` + "`mtm daemon upgrade`)")
		}
		base = st.TailscaleURL
	}
	return strings.TrimRight(base, "/") + mdweb.PathURL("/md", absPath, info.IsDir()), absPath, nil
}

func streamDaemonWebActions(ctx context.Context, socketFlag, fileFlag string, stdout interface{ Write([]byte) (int, error) }) error {
	sock := daemon.ResolveSocketPath(socketFlag)
	st, err := daemon.NewClient(sock).Status(ctx)
	if err != nil {
		return fmt.Errorf("mtm daemon not running on %s: %w", sock, err)
	}
	if st.MCPURL == "" {
		return errors.New("mtm daemon HTTP server is disabled")
	}
	streamURL := strings.TrimRight(st.MCPURL, "/") + "/md/api/actions/stream"
	if fileFlag != "" {
		abs, err := filepath.Abs(fileFlag)
		if err != nil {
			return err
		}
		streamURL += "?file=" + url.QueryEscape(abs)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("action stream returned HTTP %d", resp.StatusCode)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	eventType := ""
	for sc.Scan() {
		line := sc.Text()
		if ev, ok := strings.CutPrefix(line, "event:"); ok {
			eventType = strings.TrimSpace(ev)
			continue
		}
		if dataLine, ok := strings.CutPrefix(line, "data:"); ok {
			if eventType == "action" {
				_, _ = fmt.Fprintln(stdout, strings.TrimSpace(dataLine))
			}
			continue
		}
		if line == "" {
			eventType = ""
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

func openBrowserURL(targetURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", targetURL)
	case "linux":
		cmd = exec.Command("xdg-open", targetURL)
	default:
		return fmt.Errorf("unsupported OS %q for browser open", runtime.GOOS)
	}
	return cmd.Start()
}
