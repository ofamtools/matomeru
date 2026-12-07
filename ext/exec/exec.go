// Package exec runs argument vectors through the local process host.
package exec

import (
	"context"
	"errors"
	"fmt"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
)

var errEmptyCommand = errors.New("exec: command is required")

// LookPath finds an executable on PATH or validates an explicit path.
func LookPath(name string) (string, error) { return osexec.LookPath(name) }

// Find prefers the executable in binDir to the one on PATH.
func Find(binDir, name string) string {
	if binDir != "" {
		if path, err := LookPath(filepath.Join(binDir, name)); err == nil {
			return path
		}
	}
	path, _ := LookPath(name)
	return path
}

// DiscoverOFAMBinaries returns the paths of executable o-* files in binDir,
// ordered by name. An absent bin directory has no installed tools.
func DiscoverOFAMBinaries(binDir string) ([]string, error) {
	if binDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(binDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "o-") {
			continue
		}
		// The absolute path preserves explicit lookup for a relative binDir.
		path, err := filepath.Abs(filepath.Join(binDir, entry.Name()))
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			if bin, err := LookPath(path); err == nil {
				paths = append(paths, bin)
			}
		}
	}
	return paths, nil
}

// Start starts argv without waiting for it to exit and reaps the child.
func Start(argv []string) error {
	cmd, err := command(context.Background(), argv)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// Run waits for argv to finish and returns its stdout.
func Run(argv []string) ([]byte, error) { return RunContext(context.Background(), argv) }

// RunContext waits for argv or ctx, and returns its stdout.
func RunContext(ctx context.Context, argv []string) ([]byte, error) {
	cmd, err := command(ctx, argv)
	if err != nil {
		return nil, err
	}
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	var exit *osexec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) != 0 {
		err = fmt.Errorf("%s: %w: %s", filepath.Base(argv[0]), err, strings.TrimSpace(string(exit.Stderr)))
	}
	return out, err
}

// RunInteractive runs argv in the caller's terminal and waits for it.
func RunInteractive(argv []string) error {
	cmd, err := command(context.Background(), argv)
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func command(ctx context.Context, argv []string) (*osexec.Cmd, error) {
	if len(argv) == 0 || argv[0] == "" {
		return nil, errEmptyCommand
	}
	return osexec.CommandContext(ctx, argv[0], argv[1:]...), nil
}
