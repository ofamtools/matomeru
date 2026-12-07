package main

import (
	"bufio"
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// startDetached launches the foreground host in a separate session and waits
// for it to report the listening address, including the selected port for :0.
func startDetached(ctx context.Context, opts options) (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	readReady, writeReady, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer readReady.Close()
	defer writeReady.Close()

	child := exec.Command(executable, "--serve", "--addr", opts.addr, "--assets-dir", opts.assetsDir)
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	child.Stdout = writeReady
	if err := child.Start(); err != nil {
		return "", fmt.Errorf("start background host: %w", err)
	}
	_ = writeReady.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = readReady.Close() })
	defer stop()
	line, err := bufio.NewReader(readReady).ReadString('\n')
	if err != nil {
		_ = child.Process.Kill()
		waitErr := child.Wait()
		if ctx.Err() != nil {
			return "", fmt.Errorf("wait for background host on %s: %w", opts.addr, ctx.Err())
		}
		if waitErr != nil {
			err = waitErr
		}
		return "", fmt.Errorf("background host on %s exited before reporting its URL: %w", opts.addr, err)
	}
	address, err := url.Parse(strings.TrimSpace(line))
	if err != nil || address.Scheme != "http" || address.Host == "" {
		_ = child.Process.Kill()
		_ = child.Wait()
		return "", fmt.Errorf("background host reported an invalid URL: %q", line)
	}
	if err := child.Process.Release(); err != nil {
		return "", err
	}
	return address.Host, nil
}
