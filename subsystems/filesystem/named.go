package filesystem

import "ofam.dev/matomeru/subsystems/values"

// DefaultKey names the instance this package's shorthand functions use.
const DefaultKey = values.DefaultKey

// instances holds the named Filesystem instances of this process. The
// DefaultKey instance, unless registered, is rooted at the working
// directory.
var instances = values.NewNamed[Filesystem]("filesystem", func() *Filesystem { return New(".") })

// Get returns the instance under key (DefaultKey when key is empty).
func Get(key string) (*Filesystem, bool) { return instances.Get(key) }

// Remove drops the instance under key and reports whether there was one.
func Remove(key string) bool { return instances.Remove(key) }

// Keys lists the registered keys, sorted.
func Keys() []string { return instances.Keys() }

// Register puts inst under key (DefaultKey when key is empty), replacing any
// earlier instance.
func Register(key string, inst *Filesystem) { instances.Register(key, inst) }

// Root is Filesystem.Root on the DefaultKey instance.
func Root() string { return instances.MustDefault().Root() }

// List is Filesystem.List on the DefaultKey instance.
func List(relDir string) ([]Entry, error) { return instances.MustDefault().List(relDir) }

// Read is Filesystem.Read on the DefaultKey instance.
func Read(relPath string) (FileContent, error) { return instances.MustDefault().Read(relPath) }

// GitStatus is Filesystem.GitStatus on the DefaultKey instance.
func GitStatus() ([]GitEntry, error) { return instances.MustDefault().GitStatus() }

// GitDiff is Filesystem.GitDiff on the DefaultKey instance.
func GitDiff(relPath string) (string, error) { return instances.MustDefault().GitDiff(relPath) }

// Reader is Filesystem.Reader on the DefaultKey instance.
func Reader() values.GraphReader { return instances.MustDefault().Reader() }

// CD is Filesystem.CD on the DefaultKey instance.
func CD(path string) error { return instances.MustDefault().CD(path) }

// ParentDir is Filesystem.ParentDir on the DefaultKey instance.
func ParentDir() error { return instances.MustDefault().ParentDir() }

// RootDir is Filesystem.RootDir on the DefaultKey instance.
func RootDir() error { return instances.MustDefault().RootDir() }

// HomeDir is Filesystem.HomeDir on the DefaultKey instance.
func HomeDir() error { return instances.MustDefault().HomeDir() }

// ToggleHidden is Filesystem.ToggleHidden on the DefaultKey instance.
func ToggleHidden() bool { return instances.MustDefault().ToggleHidden() }

// CurrentDir is Filesystem.CurrentDir on the DefaultKey instance.
func CurrentDir() string { return instances.MustDefault().CurrentDir() }
