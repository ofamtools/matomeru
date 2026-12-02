// Package defaults loads the bundled JSON definitions.
package defaults

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
)

// ReadJSON reads exactly one JSON value from a bundled file.
func ReadJSON[T any](files fs.FS, name string) (T, error) {
	var value T
	b, err := fs.ReadFile(files, name)
	if err != nil {
		return value, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&value); err != nil {
		return value, fmt.Errorf("%s: %w", name, err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return value, fmt.Errorf("%s: unexpected data after JSON value", name)
	}
	return value, nil
}

// ReadRecords reads the record arrays in the top-level JSON files, in file name order.
func ReadRecords[T any](files fs.FS) ([]T, error) {
	names, err := fs.Glob(files, "*.json")
	if err != nil {
		return nil, err
	}
	var out []T
	for _, name := range names {
		rows, err := ReadJSON[[]T](files, name)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}
