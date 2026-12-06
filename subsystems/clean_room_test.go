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

var expectedSubsystems = []string{"records", "catalog", "actions", "ui", "rendering", "registry"}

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

// statefulAggregates names every stateful aggregate, result object, facade and
// engine type: each must keep ALL of its fields unexported so it is the only
// thing managing its own data and others reach it only through methods.
var statefulAggregates = []string{
	"Record", "RecordSet", "SaveResult", "Catalog", "NounProfile",
	"Evaluation", "ActionRun", "ResponderChain", "Chord", "RunState",
	"Nav", "Layout", "HintManager", "TextInput", "Region", "Page",
	"Layer", "TabBar", "JumpList", "Screen", "Frame", "ViewTree",
	"RecordsFacade", "CatalogFacade", "ActionsFacade", "UIFacade", "RenderingFacade",
	"Engine", "Loader", "Projector",
	"PagedSet", "RegistryFacade",
	"Pagination", "DataPage",
}

// TestRegistryEngineSealed pins the registry's own Engine: the name-keyed
// walk above is satisfied by any package's Engine, so this one is checked by
// path.
func TestRegistryEngineSealed(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("registry", "registry.go"), nil, 0)
	if err != nil {
		t.Fatalf("parse registry/registry.go: %v", err)
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		if name, st, ok := aggregateStruct(n, map[string]bool{"Engine": true}); ok {
			found = true
			checkSealed(t, "registry/registry.go", name, st)
		}
		return true
	})
	if !found {
		t.Error("registry/registry.go declares no Engine struct")
	}
}

// TestStatefulAggregatesEncapsulated walks every non-test Go file under
// subsystems/ and fails on any exported struct field of a stateful aggregate.
func TestStatefulAggregatesEncapsulated(t *testing.T) {
	want := map[string]bool{}
	for _, name := range statefulAggregates {
		want[name] = true
	}
	seen := map[string]bool{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if name, st, ok := aggregateStruct(n, want); ok {
				seen[name] = true
				checkSealed(t, path, name, st)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk subsystems/: %v", err)
	}
	for _, name := range statefulAggregates {
		if !seen[name] {
			t.Errorf("stateful aggregate %s not found under subsystems/ (update statefulAggregates)", name)
		}
	}
}

// aggregateStruct matches n against the struct type declarations named in want.
func aggregateStruct(n ast.Node, want map[string]bool) (string, *ast.StructType, bool) {
	spec, ok := n.(*ast.TypeSpec)
	if !ok || !want[spec.Name.Name] {
		return "", nil, false
	}
	st, ok := spec.Type.(*ast.StructType)
	return spec.Name.Name, st, ok
}

// checkSealed reports every exported or embedded field of struct name.
func checkSealed(t *testing.T, path, name string, st *ast.StructType) {
	t.Helper()
	for _, field := range st.Fields.List {
		if len(field.Names) == 0 {
			t.Errorf("subsystems/%s: %s embeds %s (embedding promotes another type's data)", path, name, exprName(field.Type))
		}
		for _, id := range field.Names {
			if id.IsExported() {
				t.Errorf("subsystems/%s: %s.%s is exported (stateful aggregates expose data only through methods)", path, name, id.Name)
			}
		}
	}
}

func exprName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.StarExpr:
		return "*" + exprName(x.X)
	case *ast.SelectorExpr:
		return exprName(x.X) + "." + x.Sel.Name
	}
	return "?"
}

// TestLoopUsesFacadeAPIOnly enforces that loop.go never reaches into a
// facade's engine: the prototype wiring talks to aggregates through methods.
func TestLoopUsesFacadeAPIOnly(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "loop.go", nil, 0)
	if err != nil {
		t.Fatalf("parse loop.go: %v", err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "engine" {
			t.Errorf("subsystems/loop.go:%d reaches into .engine (use the facade's public API)", fset.Position(sel.Pos()).Line)
		}
		return true
	})
}
