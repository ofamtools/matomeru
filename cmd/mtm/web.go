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
	"strings"
	"time"

	"ofam.dev/matomeru/app"
	"ofam.dev/matomeru/daemon"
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
	baseURLParam := oden.Parameter{
		Name:        "base-url",
		Type:        "string",
		Description: "Reachable HTTP(S) URL of the viewer host, overriding web.md.baseURL. FILE is an absolute path on that host.",
	}
	serveParams := []oden.Parameter{
		{Name: "host", Type: "string", Default: "127.0.0.1", Description: "Bind host address"},
		{Name: "port", Type: "int", Default: "4173", Description: "TCP port (0 picks an available port)"},
		{Name: "open", Type: "bool", Description: "Open the rendered page in the default browser"},
		{Name: "index", Type: "string", Description: "Persistent index JSON file path (default: ~/.local/share/matomeru/mdweb-index.json)"},
	}
	openParams := []oden.Parameter{
		socketParam,
		baseURLParam,
		{Name: "no-open", Type: "bool", Description: "Print the URL without launching the browser"},
		{Name: "json", Type: "bool", Description: "Output JSON"},
	}
	urlParams := []oden.Parameter{
		socketParam,
		baseURLParam,
		{Name: "json", Type: "bool", Description: "Output JSON"},
	}
	actionsParams := []oden.Parameter{
		socketParam,
		{Name: "file", Type: "string", Description: "Filter action events to a specific file path"},
	}

	return oden.Command{
		Name:       "web",
		Summary:    "serve or open interactive Markdown and Mermaid files in the browser",
		Usage:      "[PATH] [--port PORT] [--host ADDR] [--open] | open <FILE> | url <FILE> | actions [--file PATH]",
		Category:   "Daemon",
		Parameters: serveParams,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(serveParams)
			if err != nil {
				return err
			}
			pos := p.Positional()
			if len(pos) > 1 {
				return errors.New("usage: mtm web [PATH] [--port PORT] [--host ADDR] [--open]")
			}
			target := "."
			if len(pos) == 1 {
				target = pos[0]
			}
			return runWebServe(c.Context, target, p.String("host"), p.Int("port"), p.Bool("open"), p.String("index"), c.Stdout)
		},
		Children: []oden.Command{
			{
				Name:       "serve",
				Summary:    "run a standalone interactive Markdown HTML server for a file or directory",
				Usage:      "[PATH] [--port PORT] [--host ADDR] [--open] [--index PATH]",
				Parameters: serveParams,
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(serveParams)
					if err != nil {
						return err
					}
					pos := p.Positional()
					if len(pos) > 1 {
						return errors.New("usage: mtm web serve [PATH] [--port PORT] [--host ADDR] [--open] [--index PATH]")
					}
					target := "."
					if len(pos) == 1 {
						target = pos[0]
					}
					return runWebServe(c.Context, target, p.String("host"), p.Int("port"), p.Bool("open"), p.String("index"), c.Stdout)
				},
			},
			{
				Name:       "open",
				Summary:    "open a Markdown or Mermaid file via a local or remote mtm viewer",
				Usage:      "<FILE> [--socket PATH] [--base-url URL] [--no-open] [--json]",
				Parameters: openParams,
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(openParams)
					if err != nil {
						return err
					}
					pos := p.Positional()
					if len(pos) != 1 {
						return errors.New("usage: mtm web open <FILE> [--socket PATH] [--base-url URL] [--no-open] [--json]")
					}
					viewURL, absPath, err := resolveMarkdownURL(c.Context, p, pos[0])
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
				Summary:    "print the local or remote mtm viewer URL for a Markdown or Mermaid file",
				Usage:      "<FILE> [--socket PATH] [--base-url URL] [--json]",
				Parameters: urlParams,
				Handle: func(c *oden.Ctx) error {
					p, err := c.Parse(urlParams)
					if err != nil {
						return err
					}
					pos := p.Positional()
					if len(pos) != 1 {
						return errors.New("usage: mtm web url <FILE> [--socket PATH] [--base-url URL] [--json]")
					}
					viewURL, absPath, err := resolveMarkdownURL(c.Context, p, pos[0])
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

func runWebServe(ctx context.Context, target, host string, port int, openBrowser bool, indexPath string, stdout interface{ Write([]byte) (int, error) }) error {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("resolve path %q: %w", target, err)
	}
	st, err := os.Stat(absTarget)
	if err != nil {
		return fmt.Errorf("stat %q: %w", absTarget, err)
	}
	cfg := mdweb.Config{RootDir: absTarget, IndexPath: indexPath}
	if loadWebSettings(configDir()).Bool(app.SetWebMDAutoRefresh, true) {
		cfg.IndexRefreshInterval = mdweb.DefaultIndexRefreshInterval
	}
	if !st.IsDir() {
		cfg.RootDir = filepath.Dir(absTarget)
		cfg.DefaultFile = filepath.Base(absTarget)
	}
	h := mdweb.NewHandler(cfg)
	defer h.Close()

	if host == "" {
		host = "127.0.0.1"
	}
	addr := fmt.Sprintf("%s:%d", host, port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	defer ln.Close()

	viewURL := "http://" + ln.Addr().String() + "/"
	_, _ = fmt.Fprintf(stdout, "mtm web listening on %s\nserving: %s\n", viewURL, absTarget)
	if openBrowser {
		_ = openBrowserURL(viewURL)
	}

	srv := &http.Server{Handler: h}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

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

func loadWebSettings(cfgDir string) *config.Settings {
	var raw []byte
	if cfgDir != "" {
		if data, err := os.ReadFile(filepath.Join(cfgDir, "settings.json")); err == nil {
			raw = data
		}
	}
	defaults := app.DefaultSettings()
	settings, err := config.LoadSettings(raw, defaults)
	if err != nil {
		settings, _ = config.LoadSettings(nil, defaults)
	}
	return settings
}

func resolveMarkdownURL(ctx context.Context, flags oden.Parsed, fileArg string) (string, string, error) {
	baseURL, source := flags.String("base-url"), "--base-url"
	if !flags.Has("base-url") {
		source = app.SetWebMDBaseURL
		baseURL = loadWebSettings(configDir()).String(source, "")
	}
	if baseURL != "" {
		base, err := url.Parse(baseURL)
		if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" ||
			base.User != nil || base.ForceQuery || base.RawQuery != "" || base.Fragment != "" {
			return "", "", fmt.Errorf("%s must be an HTTP(S) URL without credentials, query, or fragment", source)
		}
		if !filepath.IsAbs(fileArg) {
			return "", "", fmt.Errorf("%s requires an absolute file path on the viewer host", source)
		}
		absPath := filepath.Clean(fileArg)
		return markdownViewURL(base, absPath), absPath, nil
	}
	absPath, err := filepath.Abs(fileArg)
	if err != nil {
		return "", "", fmt.Errorf("resolve file %q: %w", fileArg, err)
	}
	if st, err := os.Stat(absPath); err != nil {
		return "", "", fmt.Errorf("stat %q: %w", absPath, err)
	} else if st.IsDir() {
		return "", "", fmt.Errorf("%q is a directory; pass a .md or .mmd file or run `mtm web %s`", absPath, fileArg)
	}
	sock := daemon.ResolveSocketPath(flags.String("socket"))
	st, err := daemon.NewClient(sock).Status(ctx)
	if err != nil {
		return "", "", fmt.Errorf("mtm daemon not running on %s (start `mtm` or run `mtm web %s`): %w", sock, fileArg, err)
	}
	if st.MCPURL == "" {
		return "", "", errors.New("mtm daemon HTTP server is disabled")
	}
	base, err := url.Parse(st.MCPURL)
	if err != nil {
		return "", "", fmt.Errorf("parse daemon HTTP URL: %w", err)
	}
	return markdownViewURL(base, absPath), absPath, nil
}

func markdownViewURL(base *url.URL, file string) string {
	view := base.JoinPath("md", "view")
	view.RawQuery = url.Values{"file": {file}}.Encode()
	return view.String()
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
