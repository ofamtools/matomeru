package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
)

// loadBindingDropIns reads only drop-in files, in lexical filename order.
// bindings.json remains the editor-owned highest-precedence layer.
func loadBindingDropIns(dir string) ([]core.Binding, []error) {
	entries, err := os.ReadDir(filepath.Join(dir, "bindings"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{err}
	}
	var rows []core.Binding
	var problems []error
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if entry.IsDir() || (ext != ".json" && ext != ".jsonc") {
			continue
		}
		path := filepath.Join(dir, "bindings", entry.Name())
		raw, err := os.ReadFile(path)
		var next []core.Binding
		if err == nil {
			next, err = config.LoadBindings(raw)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", path, err))
			continue
		}
		rows = config.MergeBindings(rows, next)
	}
	return rows, problems
}
func (a *App) loadBindingDropIns(dir string) {
	rows, problems := loadBindingDropIns(dir)
	for _, err := range problems {
		a.warn("%v", err)
	}
	for _, d := range config.CheckBindings(Modes(), rows, a.bind.specs...) {
		if d.Severity == config.SevError {
			a.warn("bindings/: row %d: %s", d.Index+1, d.Message)
		}
	}
	// Retain every raw row: extension verbs may be mounted after startup.
	// baseBindings validates against the current command catalog on each rebuild.
	a.bind.dropInBindings = rows
	a.bind.bindings = config.MergeBindings(a.baseBindings(), a.bind.userBindings)
}
