package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const marker = "ext-exec-fixture"

func TestProcessFixture(t *testing.T) {
	i := slices.Index(os.Args, marker)
	if i < 0 {
		return
	}
	args := os.Args[i+1:]
	switch args[0] {
	case "echo":
		if err := json.NewEncoder(os.Stdout).Encode(args[1:]); err != nil {
			t.Fatal(err)
		}
	case "fail":
		fmt.Fprint(os.Stderr, "fixture process failed")
		os.Exit(5)
	case "write":
		if err := os.WriteFile(args[1], []byte("started"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	os.Exit(0)
}

func fixtureArgv(t *testing.T, args ...string) []string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return append([]string{path, "-test.run=^TestProcessFixture$", "--", marker}, args...)
}

func TestRunPreservesArgumentsAndErrors(t *testing.T) {
	want := []string{"space separated", "$(literal)", "-n", ""}
	out, err := Run(fixtureArgv(t, append([]string{"echo"}, want...)...))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil || !slices.Equal(got, want) {
		t.Fatalf("Run = %s, %v, want %q", out, err, want)
	}

	if _, err := Run(fixtureArgv(t, "fail")); err == nil || !strings.Contains(err.Error(), "fixture process failed") {
		t.Errorf("Run did not return child stderr: %v", err)
	}
	if _, err := Run(nil); err == nil {
		t.Error("Run accepted an empty argv")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunContext(ctx, fixtureArgv(t, "echo")); !errors.Is(err, context.Canceled) {
		t.Errorf("RunContext error = %v, want context.Canceled", err)
	}
}

func TestStartLaunchesArgv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file with spaces")
	if err := Start(fixtureArgv(t, "write", path)); err != nil {
		t.Fatal(err)
	}
	wait, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ticks := time.NewTicker(20 * time.Millisecond)
	defer ticks.Stop()
	for {
		select {
		case <-wait.Done():
			t.Fatalf("child did not write %s: %v", path, wait.Err())
		case <-ticks.C:
			if content, err := os.ReadFile(path); err == nil && string(content) == "started" {
				return
			}
		}
	}
}

func TestDiscoverOFAMBinaries(t *testing.T) {
	dir := t.TempDir()
	for name, mode := range map[string]os.FileMode{"o-z": 0o700, "o-a": 0o700, "o-data": 0o600, "other": 0o700} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "o-folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("o-z", filepath.Join(dir, "o-link")); err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dir, "o-a"), filepath.Join(dir, "o-link"), filepath.Join(dir, "o-z")}
	got, err := DiscoverOFAMBinaries(dir)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("DiscoverOFAMBinaries = %v, %v, want %v", got, err, want)
	}
	if got, err := DiscoverOFAMBinaries(filepath.Join(dir, "absent")); len(got) != 0 || err != nil {
		t.Errorf("DiscoverOFAMBinaries on absent directory = %v, %v", got, err)
	}
	if got := Find(dir, "o-a"); got != want[0] {
		t.Errorf("Find = %q, want %q", got, want[0])
	}
}
