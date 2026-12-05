package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"ofam.dev/matomeru/daemon"
)

// The tests may themselves run inside a pane of mtm: the pane and task of
// that pane must not become the defaults of the tools under test.
//
// No test reaches a real daemon by accident: MTM_SOCKET points at a socket
// in a temp dir, so a command that dials the default socket finds nothing
// there instead of the owner's running daemon. And the test binary is never
// a daemon: a command that finds no daemon starts os.Executable() as
// "daemon serve" (daemon.Client.EnsureRunning), which under go test is this
// binary; run that way it would run the whole suite again (each run
// starting more), detached and never stopped. Started so, it exits at
// once, and the command reports the daemon unavailable.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "daemon" {
		fmt.Fprintln(os.Stderr, "mtm.test: the test binary does not serve a daemon (a test asked for one without starting its own)")
		os.Exit(3)
	}
	os.Unsetenv("MTM_PANE_ID")
	os.Unsetenv("MTM_TASK_ID")
	dir, err := os.MkdirTemp("", "mtmsock")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv(daemon.EnvSocket, filepath.Join(dir, "mtm.sock"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
