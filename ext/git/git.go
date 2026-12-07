// Package git reads repository metadata and changes through the Git CLI.
package git

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// StatusEntry is one porcelain status row. Paths are relative to the
// directory queried, and OrigPath is set for copies and renames.
type StatusEntry struct {
	Path, OrigPath  string
	Index, Worktree string
}

// Root returns the absolute path of dir's repository worktree root.
func Root(dir string) (string, error) {
	out, err := run(dir, "rev-parse", "--show-toplevel")
	return strings.TrimSuffix(out, "\n"), err
}

// Status returns changed and untracked paths under dir.
func Status(dir string) ([]StatusEntry, error) {
	prefix, err := run(dir, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	out, err := run(dir, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", ".")
	if err != nil {
		return nil, err
	}

	prefix = strings.TrimSuffix(prefix, "\n")
	parts := strings.Split(out, "\x00")
	entries := make([]StatusEntry, 0)
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		if len(part) < 4 {
			continue
		}
		entry := StatusEntry{Index: part[:1], Worktree: part[1:2], Path: strings.TrimPrefix(part[3:], prefix)}
		if strings.ContainsAny(entry.Index, "RC") && i+1 < len(parts) {
			i++
			entry.OrigPath = strings.TrimPrefix(parts[i], prefix)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// Diff returns the staged and unstaged changes to the literal path under dir.
// An empty path selects the entire directory.
func Diff(dir, path string) (string, error) {
	if path == "" {
		path = "."
	}
	if _, err := run(dir, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		// In a new repository HEAD is absent; the staged and unstaged
		// patches together describe the working tree.
		staged, stagedErr := diff(dir, "--cached", "--", path)
		unstaged, unstagedErr := diff(dir, "--", path)
		return staged + unstaged, errors.Join(stagedErr, unstagedErr)
	}
	return diff(dir, "HEAD", "--", path)
}

func diff(dir string, args ...string) (string, error) {
	settings := []string{"--literal-pathspecs", "-c", "diff.mnemonicPrefix=false", "-c", "diff.noprefix=false",
		"diff", "--no-color", "--no-ext-diff", "--no-textconv"}
	return run(dir, append(settings, args...)...)
}

func run(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, detail)
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}
