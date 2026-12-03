package matomeru_deps_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// bracketPageCommands are the only commands `[` and `]` may run: changing
// pages (owner, 2026-12-03: "[ and ] are reserved exclusively for changing
// pages").
var bracketPageCommands = []string{"page.prev", "page.next"}

// bracketRowRoots are the folders whose JSON ships binding rows: the app's
// keymap (app/bindings) and the catalogs matomeru ships for its nouns and
// extensions (defaults/).
var bracketRowRoots = []string{"app/bindings", "defaults"}

// TestBracketKeysOnlyChangePages fails on any shipped binding row that binds
// `[` or `]` (bare, after g, or anywhere in a key sequence) to a command
// other than page.prev / page.next. Every object with a "keys" list in the
// JSON under bracketRowRoots is a row.
func TestBracketKeysOnlyChangePages(t *testing.T) {
	var bad []string
	for _, root := range bracketRowRoots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != ".json" || strings.Contains(path, "testdata") {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var v any
			if json.Unmarshal(stripLineComments(b), &v) != nil {
				return nil // not a JSON document this test reads (a JSONC file without rows)
			}
			for _, row := range bindingRowsIn(v) {
				keys, _ := row["keys"].([]any)
				if !slices.ContainsFunc(keys, func(k any) bool { return k == "[" || k == "]" }) {
					continue
				}
				if cmd, _ := row["command"].(string); !slices.Contains(bracketPageCommands, cmd) {
					seq, _ := json.Marshal(keys)
					bad = append(bad, path+": mode "+asString(row["mode"])+" scope "+asString(row["scope"])+" keys "+string(seq)+" -> "+asString(row["command"]))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(bad) > 0 {
		t.Fatalf("[ and ] are reserved for changing pages (page.prev / page.next); move these rows to another key:\n%s", strings.Join(bad, "\n"))
	}
}

// bindingRowsIn returns every JSON object below v that has a "keys" list.
func bindingRowsIn(v any) []map[string]any {
	var out []map[string]any
	switch x := v.(type) {
	case map[string]any:
		if _, ok := x["keys"].([]any); ok {
			out = append(out, x)
		}
		for _, c := range x {
			out = append(out, bindingRowsIn(c)...)
		}
	case []any:
		for _, c := range x {
			out = append(out, bindingRowsIn(c)...)
		}
	}
	return out
}

// stripLineComments drops whole-line // comments (the JSONC the binding
// files allow).
func stripLineComments(b []byte) []byte {
	lines := strings.Split(string(b), "\n")
	out := lines[:0]
	for _, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l), "//") {
			out = append(out, l)
		}
	}
	return []byte(strings.Join(out, "\n"))
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}
