package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func gitFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git is unavailable")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, dir, "init", "--quiet")
	return dir
}

func fixtureGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := run(dir, args...); err != nil {
		t.Fatal(err)
	}
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRootAndPorcelainStatusInSubdirectory(t *testing.T) {
	dir := gitFixture(t)
	sub := filepath.Join(dir, "sub dir")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(sub, "original tab\t.txt"), "committed\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--quiet", "-m", "fixture")
	fixtureGit(t, sub, "mv", "original tab\t.txt", "new name.txt")
	writeFixture(t, filepath.Join(sub, "untracked\nfile"), "untracked\n")
	writeFixture(t, filepath.Join(dir, "outside.txt"), "outside\n")

	root, err := Root(sub)
	if err != nil || root != dir {
		t.Fatalf("Root(%q) = %q, %v, want %q", sub, root, err, dir)
	}
	status, err := Status(sub)
	want := []StatusEntry{
		{Path: "new name.txt", OrigPath: "original tab\t.txt", Index: "R", Worktree: " "},
		{Path: "untracked\nfile", Index: "?", Worktree: "?"},
	}
	if err != nil || !slices.Equal(status, want) {
		t.Fatalf("Status(%q) = %+v, %v, want %+v", sub, status, err, want)
	}
	if _, err := Root(t.TempDir()); err == nil {
		t.Error("Root accepted a directory outside a repository")
	}
}

func TestDiffBeforeFirstCommitUsesLiteralPath(t *testing.T) {
	dir := gitFixture(t)
	name := "test[1].txt"
	writeFixture(t, filepath.Join(dir, name), "staged literal\n")
	writeFixture(t, filepath.Join(dir, "test1.txt"), "another staged path\n")
	fixtureGit(t, dir, "add", ".")
	writeFixture(t, filepath.Join(dir, name), "unstaged literal\n")

	diff, err := Diff(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"+staged literal", "+unstaged literal"} {
		if !strings.Contains(diff, line) {
			t.Errorf("diff for %q lacks %q:\n%s", name, line, diff)
		}
	}
	if strings.Contains(diff, "another staged path") {
		t.Errorf("diff treated %q as a glob:\n%s", name, diff)
	}
}
