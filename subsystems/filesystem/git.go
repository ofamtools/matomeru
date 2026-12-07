package filesystem

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"ofam.dev/matomeru/ext/git"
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

func (e *engine) GitStatus() ([]GitEntry, error) {
	status, err := git.Status(e.root)
	if err != nil {
		return nil, fmt.Errorf("filesystem: %w", err)
	}
	entries := make([]GitEntry, 0, len(status))
	for _, row := range status {
		entries = append(entries, GitEntry{
			Path: row.Path, OrigPath: row.OrigPath, Index: row.Index, Worktree: row.Worktree,
			Status: statusWords.word(row.Index, row.Worktree),
		})
	}
	return entries, nil
}

func (e *engine) GitDiff(relPath string) (string, error) {
	rel, _, err := e.resolve(relPath)
	if err != nil {
		return "", err
	}
	diff, err := git.Diff(e.root, rel)
	if err != nil {
		return diff, fmt.Errorf("filesystem: %w", err)
	}
	return diff, nil
}
