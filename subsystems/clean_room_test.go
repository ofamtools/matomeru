package subsystems_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var expectedSubsystems = []string{"records", "catalog", "actions", "ui", "rendering"}

// TestSubsystemLayout enforces that every subsystem has subsystems/<name>.go
// beside subsystems/<name>/ and NEVER a subsystems/<name>/facade.go file.
func TestSubsystemLayout(t *testing.T) {
	for _, name := range expectedSubsystems {
		facade := name + ".go"
		if _, err := os.Stat(facade); err != nil {
			t.Errorf("missing facade file subsystems/%s: %v", facade, err)
		}
		info, err := os.Stat(name)
		if err != nil || !info.IsDir() {
			t.Errorf("missing implementation directory subsystems/%s", name)
		}
		if _, err := os.Stat(filepath.Join(name, "facade.go")); err == nil {
			t.Errorf("forbidden subsystems/%s/facade.go exists (facade must live at subsystems/%s.go)", name, name)
		}
	}
}

// TestUIValuesPure enforces that subsystems/values/ imports ONLY stdlib packages
// (zero ochazuke, data, sqlite, os, net, app, views, or mcpui).
func TestUIValuesPure(t *testing.T) {
	forbiddenStd := map[string]bool{"os": true, "net": true, "net/http": true, "database/sql": true, "os/exec": true}
	fset := token.NewFileSet()
	err := filepath.WalkDir("values", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, imp := range file.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if strings.Contains(p, ".") || forbiddenStd[p] {
				t.Errorf("%s imports forbidden package %q (subsystems/values must stay pure stdlib)", path, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk values/: %v", err)
	}
}

// TestFacadePurity enforces that every exported method on subsystems/<name>.go
// is thin delegation (at most 3 statements; zero business logic).
func TestFacadePurity(t *testing.T) {
	fset := token.NewFileSet()
	for _, name := range expectedSubsystems {
		path := name + ".go"
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() || fn.Body == nil {
				continue
			}
			if len(fn.Body.List) > 3 {
				t.Errorf("subsystems/%s %s has %d statements (facade methods must delegate in <= 3 statements)", path, fn.Name.Name, len(fn.Body.List))
			}
		}
	}
}

// TestSubsystemsCleanRoom enforces the clean-room firewall: zero imports of
// legacy app/, views/, or mcpui/ anywhere under subsystems/.
func TestSubsystemsCleanRoom(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, imp := range file.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range []string{"ofam.dev/matomeru/app", "ofam.dev/matomeru/views", "ofam.dev/matomeru/mcpui"} {
				if p == bad || strings.HasPrefix(p, bad+"/") {
					t.Errorf("subsystems/%s violates clean-room firewall by importing %q", path, p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk subsystems/: %v", err)
	}
}
