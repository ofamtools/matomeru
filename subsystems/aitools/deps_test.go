package aitools_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestDependencyFirewall(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	const module = "ofam.dev/matomeru/"
	for _, file := range files {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.SplitN(path, "/", 2)[0], ".") {
				continue // standard library
			}
			switch path {
			case module + "subsystems/values", module + "setup",
				module + "ext/exec", module + "subsystems/aitools", module + "subsystems/filesystem":
			default:
				t.Errorf("%s imports %s outside the AI tools boundary", file, path)
			}
		}
	}
}
