package app

import (
	"embed"
	"fmt"
	"io/fs"
	"slices"

	"ofam.dev/ochazuke/config"
	"ofam.dev/ochazuke/core"
)

// Built-in binding rows that are data: every app/bindings/*.json file is a
// list of rows in the format of the user's bindings.json, read by the same
// loader, in file name order.
//
//go:embed bindings/*.json
var bindingFiles embed.FS

// dataBindings are the built-in binding rows defined in app/bindings/*.json.
func dataBindings() []core.Binding {
	rows, err := loadDataBindings(bindingFiles)
	if err != nil {
		panic(err) // an embedded file is part of the build; TestDataBindingsLoad reads them all
	}
	return rows
}

func loadDataBindings(files fs.FS) ([]core.Binding, error) {
	names, err := fs.Glob(files, "bindings/*.json")
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var out []core.Binding
	for _, name := range names {
		b, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		rows, err := config.LoadBindings(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, rows...)
	}
	return out, nil
}
