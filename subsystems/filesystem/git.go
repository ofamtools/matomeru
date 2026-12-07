package filesystem

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// GitEntry is one changed or untracked path of the root's git status.
type GitEntry struct {
	Path     string `json:"path"`               // relative to the root
	OrigPath string `json:"origPath,omitempty"` // where a renamed or copied path came from
	Index    string `json:"index"`              // the staged change's code, " " when none
	Worktree string `json:"worktree"`           // the unstaged change's code, " " when none
	Status   string `json:"status"`             // the change in a word (git_status.json)
}

// Staged reports whether the entry has a change in the index.
func (g GitEntry) Staged() bool { return g.Index != " " && g.Index != "?" && g.Index != "!" }

// Code is the entry's two-letter porcelain code.
func (g GitEntry) Code() string { return g.Index + g.Worktree }

// statusWords names each porcelain code in a word; "codes" match the whole
// two-letter code, "letters" either letter of it, first match wins.
//
//go:embed git_status.json
var statusWordsJSON []byte

var statusWords = mustStatusWords()

type statusTable struct {
	Codes   map[string]string `json:"codes"`
	Letters []struct {
		Letter string `json:"letter"`
		Word   string `json:"word"`
	} `json:"letters"`
}

func mustStatusWords() statusTable {
	var table statusTable
	if err := json.Unmarshal(statusWordsJSON, &table); err != nil {
		panic("subsystems/filesystem: git_status.json: " + err.Error())
	}
	return table
}

// word is the status word of the porcelain code index+worktree.
func (t statusTable) word(index, worktree string) string {
	if w, ok := t.Codes[index+worktree]; ok {
		return w
	}
	for _, l := range t.Letters {
		if index == l.Letter || worktree == l.Letter {
			return l.Word
		}
	}
	return "changed"
}

// git runs git in the root and returns its output.
func (e *engine) git(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", e.root}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("filesystem: git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func (e *engine) GitStatus() ([]GitEntry, error) {
	prefix, err := e.git("rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	out, err := e.git("status", "--porcelain=v1", "-z", "--untracked-files=all", "--", ".")
	if err != nil {
		return nil, err
	}
	return parseStatus(out, strings.TrimSpace(prefix)), nil
}

// parseStatus reads `git status --porcelain=v1 -z` output: NUL-ended
// "XY path" entries, a renamed or copied one followed by its old path.
// Paths lose prefix, the root's place inside its repository.
func parseStatus(out, prefix string) []GitEntry {
	parts := strings.Split(out, "\x00")
	entries := []GitEntry{}
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		if len(part) < 4 {
			continue
		}
		entry := GitEntry{Index: part[:1], Worktree: part[1:2], Path: strings.TrimPrefix(part[3:], prefix)}
		entry.Status = statusWords.word(entry.Index, entry.Worktree)
		if strings.ContainsAny(entry.Index, "RC") && i+1 < len(parts) {
			i++
			entry.OrigPath = strings.TrimPrefix(parts[i], prefix)
		}
		entries = append(entries, entry)
	}
	return entries
}

func (e *engine) GitDiff(relPath string) (string, error) {
	rel, _, err := e.resolve(relPath)
	if err != nil {
		return "", err
	}
	if rel == "" {
		rel = "."
	}
	if _, err := e.git("rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		// No commit yet: there is no HEAD to compare with, so show what
		// the index holds beside what is not yet staged.
		staged, err := e.diff("--cached", "--", rel)
		unstaged, err2 := e.diff("--", rel)
		return staged + unstaged, errors.Join(err, err2)
	}
	return e.diff("HEAD", "--", rel)
}

// diffSettings pin the diff's form, so it reads the same whatever the
// user's git config says: a/ and b/ prefixes, no colour, no external tool.
var diffSettings = []string{"-c", "diff.mnemonicPrefix=false", "-c", "diff.noprefix=false", "diff", "--no-color", "--no-ext-diff"}

// diff runs git diff with args in the pinned form.
func (e *engine) diff(args ...string) (string, error) {
	return e.git(append(slices.Clone(diffSettings), args...)...)
}
