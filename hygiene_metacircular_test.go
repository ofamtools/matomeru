package matomeru_deps_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// metaNounKinds are the concepts the system itself is made of. Each is a
// noun like any other: registered, inspectable, annotatable with notes. The
// page noun's kind is ui.page.
var metaNounKinds = []string{
	"noun", "verb", "binding", "trait", "component", "setting", "mode", "route", "field", "ui.page",
}

// TestMetaCircularSelfCompleteness asserts that every system concept has a
// noun file in data/nouns, and that the built-in registry is built only from
// those files (data.DefaultSchemas registers data.EmbeddedSchemas and no
// literal; TestEmbeddedNounFilesLoad in data checks every file registers).
func TestMetaCircularSelfCompleteness(t *testing.T) {
	kinds := map[string]bool{}
	paths, err := filepath.Glob(filepath.Join("data", "nouns", "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no noun files: %v", err)
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var noun struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal(raw, &noun); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		kinds[noun.Kind] = true
	}
	for _, kind := range metaNounKinds {
		if !kinds[kind] {
			t.Errorf("system concept %q has no noun file data/nouns/%s.json", kind, kind)
		}
	}
	body := funcBody(t, filepath.Join("data", "schema.go"), "DefaultSchemas")
	if !strings.Contains(body, "EmbeddedSchemas()") {
		t.Errorf("DefaultSchemas must register the embedded noun files:\n%s", body)
	}
}

func funcBody(t *testing.T, path, name string) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range file.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == name {
			return string(src[fset.Position(fd.Body.Pos()).Offset:fset.Position(fd.Body.End()).Offset])
		}
	}
	t.Fatalf("%s: no func %s", path, name)
	return ""
}

// schemaInstanceTypes are the data types whose instances belong in noun
// files. A literal of one in Go code that names its subject (a Kind or Name
// that is a string or a Kind*/Col* constant) or carries values is an instance.
var schemaInstanceTypes = map[string]bool{
	"Schema": true, "FieldSpec": true, "StatusColumn": true, "StatusValue": true, "RelationSpec": true,
}

// TestNoGoDefinedNounSchemas scans data/ for noun definitions written as Go
// literals. Code builds schemas only from values it was given (a kind
// variable, a decoded file); every built-in noun lives in data/nouns/*.json.
func TestNoGoDefinedNounSchemas(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir("data", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if name := literalTypeName(lit.Type); schemaInstanceTypes[name] && isInstanceLiteral(lit) {
				t.Errorf("%s: %s literal defines a noun instance in Go; move it to data/nouns/*.json", fset.Position(lit.Pos()), name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func literalTypeName(expr ast.Expr) string {
	switch x := expr.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	case *ast.ArrayType:
		return literalTypeName(x.Elt)
	}
	return ""
}

// isInstanceLiteral reports a literal that names a fixed subject or carries
// declared content. A zero literal or one built from variables is code.
func isInstanceLiteral(lit *ast.CompositeLit) bool {
	if _, isSlice := lit.Type.(*ast.ArrayType); isSlice {
		return len(lit.Elts) > 0
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, _ := kv.Key.(*ast.Ident)
		if key == nil {
			continue
		}
		switch key.Name {
		case "Fields", "Values", "StatusColumns", "Relations", "BadgeRules", "GutterRules", "StyleRules":
			return true
		case "Kind", "Name", "Title":
			if isFixedValue(kv.Value) {
				return true
			}
		}
	}
	return false
}

func isFixedValue(expr ast.Expr) bool {
	switch x := expr.(type) {
	case *ast.BasicLit:
		return true
	case *ast.Ident:
		return strings.HasPrefix(x.Name, "Kind") || strings.HasPrefix(x.Name, "Col")
	}
	return false
}
