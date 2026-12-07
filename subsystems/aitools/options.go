package aitools

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"ofam.dev/matomeru/ext/aitoolhost"
	"ofam.dev/matomeru/setup"
)

// ScanRoot is one directory discovery reads: its tools are all of ToolKind
// and installed for Harness. Dir is absolute, or relative to the home
// directory.
type ScanRoot struct {
	Dir      string `json:"dir"`
	Harness  string `json:"harness"`
	ToolKind string `json:"toolKind"`
}

// Launch is one prepared run handed to a Spawner: the harness CLI's argv,
// the directory it runs in and the prompt it carries.
type Launch struct {
	RunID   string
	Harness string
	Model   string
	Cwd     string
	Prompt  string
	Argv    []string
}

// Spawner starts a Launch, in a Matomeru pane or anywhere else, and answers
// the pane it runs in.
type Spawner interface {
	Spawn(l Launch) (paneID string, err error)
}

// ExecRunner runs an opener's argv.
type ExecRunner interface {
	Run(argv []string) error
}

// Options configures one AITools. Every zero field takes its default: the
// user's home, the harness scan roots of harnesses.json, Matomeru's
// embedded skills and rules, ~/bin, $EDITOR (else nvim), this OS, a
// Matomeru pane spawner and an OS opener.
type Options struct {
	Home       string
	ScanRoots  []ScanRoot
	Builtin    fs.FS
	Rules      string
	NoBuiltin  bool
	BinDir     string
	Editor     string
	GOOS       string
	Spawner    Spawner
	ExecRunner ExecRunner
}

// settings is Options with every default resolved.
type settings struct {
	home    string
	roots   []ScanRoot
	builtin fs.FS
	rules   string
	binDir  string
	editor  string
	goos    string
	mtm     string
	spawner Spawner
	exec    ExecRunner
}

func resolve(o Options) settings {
	s := settings{home: o.Home, roots: slices.Clone(o.ScanRoots), builtin: o.Builtin, rules: o.Rules, binDir: o.BinDir,
		editor: o.Editor, goos: o.GOOS, spawner: o.Spawner, exec: o.ExecRunner}
	if s.home == "" {
		s.home, _ = os.UserHomeDir()
	}
	if s.roots == nil {
		s.roots = harnesses.Roots
	}
	if !o.NoBuiltin {
		s.builtin, s.rules = firstFS(s.builtin, setup.SkillsFS()), firstText(s.rules, setup.OFAMRulesBlock())
	}
	s.binDir = firstText(s.binDir, filepath.Join(s.home, "bin"))
	s.editor = firstText(s.editor, os.Getenv("EDITOR"), "nvim")
	s.goos = firstText(s.goos, runtime.GOOS)
	s.mtm = firstText(aitoolhost.Find(s.binDir, "mtm"), "mtm")
	if s.spawner == nil {
		s.spawner = paneSpawner{mtm: s.mtm}
	}
	return s
}

// rootDir is root's directory made absolute against the home directory.
func (s settings) rootDir(root ScanRoot) string {
	if filepath.IsAbs(root.Dir) {
		return root.Dir
	}
	return filepath.Join(s.home, filepath.FromSlash(root.Dir))
}

func firstFS(a, b fs.FS) fs.FS {
	if a != nil {
		return a
	}
	return b
}

func firstText(options ...string) string {
	for _, o := range options {
		if o != "" {
			return o
		}
	}
	return ""
}
