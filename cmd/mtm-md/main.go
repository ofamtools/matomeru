package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"ofam.dev/matomeru/mdweb"
)

const defaultAddr = "127.0.0.1:64777"

type options struct {
	addr      string
	assetsDir string
	viewPath  string
	noOpen    bool
	serve     bool
	detach    bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr, openBrowser); err != nil {
		fmt.Fprintln(os.Stderr, "mtm-md:", err)
		os.Exit(1)
	}
}

func parseOptions(args []string, stderr io.Writer) (options, error) {
	var opts options
	flags := flag.NewFlagSet("mtm-md", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: mtm-md [options] [open] FILE")
		fmt.Fprintln(stderr, "       mtm-md --serve [options] [FILE]")
		flags.PrintDefaults()
	}
	flags.StringVar(&opts.addr, "addr", defaultAddr, "loopback host and port (0 picks a port)")
	flags.StringVar(&opts.assetsDir, "assets-dir", "", "asset overrides (default: $MTM_MDWEB_DIR or ~/.config/matomeru/mdweb)")
	flags.BoolVar(&opts.noOpen, "no-open", false, "print the URL without opening a browser")
	flags.BoolVar(&opts.serve, "serve", false, "serve in the foreground without opening a browser")
	flags.BoolVar(&opts.detach, "detach", false, "start the host in the background")

	// Parse flags on either side of the file name, while preserving --.
	var positional []string
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			positional = append(positional, args[1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			args = args[1:]
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		count := 1
		if !hasValue && (name == "addr" || name == "assets-dir") {
			count = min(2, len(args))
		}
		if err := flags.Parse(args[:count]); err != nil {
			return opts, err
		}
		args = args[count:]
	}

	if len(positional) > 0 && positional[0] == "open" {
		positional = positional[1:]
		if len(positional) == 0 {
			return opts, errors.New("open requires a file")
		}
	}
	if len(positional) > 1 {
		return opts, errors.New("expected one file")
	}
	if opts.serve && opts.detach {
		return opts, errors.New("--serve and --detach cannot be combined")
	}
	if len(positional) == 0 && !opts.serve {
		return opts, errors.New("a file is required unless --serve is set")
	}
	var err error
	opts.addr, err = loopbackAddr(opts.addr)
	if err != nil {
		return opts, err
	}
	opts.viewPath = basePath + "/"
	if len(positional) == 1 {
		absPath, err := filepath.Abs(positional[0])
		if err != nil {
			return opts, err
		}
		info, err := os.Stat(absPath)
		if err != nil {
			return opts, err
		}
		opts.viewPath = mdweb.PathURL(basePath, absPath, info.IsDir())
		if !info.Mode().IsRegular() || !strings.HasPrefix(opts.viewPath, basePath+"/view?") {
			return opts, fmt.Errorf("expected a Markdown or Mermaid file: %q", absPath)
		}
	}
	return opts, nil
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, open func(context.Context, string) error) error {
	opts, err := parseOptions(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}

	publish := func(addr string) error {
		target := "http://" + addr + opts.viewPath
		if _, err := fmt.Fprintln(stdout, target); err != nil {
			return err
		}
		if !opts.noOpen && !opts.serve {
			if err := open(ctx, target); err != nil {
				fmt.Fprintf(stderr, "mtm-md: open browser: %v\n", err)
			}
		}
		return nil
	}

	if opts.detach {
		if hostListening(ctx, opts.addr) {
			return publish(opts.addr)
		}
		addr, err := startDetached(ctx, opts)
		if err != nil {
			// Another invocation may have bound the address while the child started.
			if hostListening(ctx, opts.addr) {
				return publish(opts.addr)
			}
			return err
		}
		return publish(addr)
	}
	listener, err := net.Listen("tcp", opts.addr)
	if err != nil {
		if !opts.serve && errors.Is(err, syscall.EADDRINUSE) && hostListening(ctx, opts.addr) {
			return publish(opts.addr)
		}
		return fmt.Errorf("listen on %s: %w", opts.addr, err)
	}
	defer listener.Close()
	return serveHost(ctx, listener, opts.assetsDir, publish)
}

func openBrowser(ctx context.Context, target string) error {
	command := "xdg-open"
	if runtime.GOOS == "darwin" {
		command = "open"
	}
	return exec.CommandContext(ctx, command, target).Run()
}
