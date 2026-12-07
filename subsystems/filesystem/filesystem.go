// Package filesystem is the clean-room filesystem subsystem: one Filesystem
// over a root directory that lists and reads its files and reports their
// git status and diffs. Every path is relative to the root and stays inside
// it. Files also read as records of the file noun (Reader), so a page lists
// them like any other record.
package filesystem

import "ofam.dev/matomeru/subsystems/values"

// Filesystem is the filesystem subsystem's entry point: List, Read,
// GitStatus and GitDiff under one root directory.
type Filesystem struct {
	engine *engine
}

// New returns the filesystem subsystem rooted at rootDir.
func New(rootDir string) *Filesystem { return &Filesystem{engine: newEngine(rootDir)} }

// Root returns the absolute root directory.
func (f *Filesystem) Root() string { return f.engine.Root() }

// List returns the entries of directory relDir ("" is the root),
// directories first, each by name.
func (f *Filesystem) List(relDir string) ([]Entry, error) { return f.engine.List(relDir) }

// Read returns the file at relPath.
func (f *Filesystem) Read(relPath string) (FileContent, error) { return f.engine.Read(relPath) }

// GitStatus returns the changed and untracked files under the root; an
// empty list when everything is clean.
func (f *Filesystem) GitStatus() ([]GitEntry, error) { return f.engine.GitStatus() }

// GitDiff returns the diff of relPath ("" is the whole root) against HEAD:
// its staged and unstaged changes together.
func (f *Filesystem) GitDiff(relPath string) (string, error) { return f.engine.GitDiff(relPath) }

// Reader returns the files as records of the file noun, for the reader
// other subsystems resolve records with.
func (f *Filesystem) Reader() values.GraphReader { return f.engine }
