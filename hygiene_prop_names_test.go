package matomeru_deps_test

import (
	"encoding/json"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// TestNoSchemaFieldsInHandlers fails when a verb handler in app/ (a func
// taking core.State and core.Command and returning core.StepResult) names
// a property its nouns declare (data/nouns/*.json, data/universal_fields.json)
// in Go: as a map key it writes, or as the argument of a record read
// (.Text, .Bool, .Int, .Float, .Field). A verb that changes one property
// is a composed row over the generic property verbs (record.prop.set,
// .toggle, .cycle: app/prop_verbs.go) with the property as an arg in data.
// The per-file ceilings hold the handlers that still name one (listed with
// reasons in the lane report, verbs-any-property 2026-12-04); they only
// shrink.
func TestNoSchemaFieldsInHandlers(t *testing.T) {
	assertFileRatchet(t, []string{"app"}, schemaFieldHandlerFindings(t), schemaFieldHandlerCeilings,
		"schemaFieldHandlerCeilings", "schema property name(s) in a verb handler; pass the property as an arg to record.prop.* in data instead")
}

// schemaFieldHandlerCeilings: SHRINK-ONLY. A lower count asks for its
// ceiling to be lowered; a file at zero loses its entry.
var schemaFieldHandlerCeilings = map[string]int{
	"app/capture.go":            2,
	"app/clipboard_exchange.go": 1,
	"app/commands_run.go":       10,
	"app/daily_outline.go":      2,
	"app/ext_catalog.go":        3,
	"app/ext_install.go":        3,
	"app/features_page.go":      3,
	"app/ideas.go":              2,
	"app/inspect.go":            7,
	"app/live.go":               4,
	"app/outline_triage.go":     2,
	"app/pages_picker.go":       2,
	"app/panes_composer.go":     1,
	"app/panes_questions.go":    1,
	"app/panes_side.go":         3,
	"app/panes_terminal.go":     5,
	"app/pinned_agents.go":      2,
	"app/project_home.go":       2,
	"app/project_portal.go":     6,
	"app/prop_verbs.go":         1,
	"app/property_add.go":       3,
	"app/queue_page.go":         5,
	"app/records.go":            11,
	"app/reminders.go":          9,
	"app/schedules.go":          6,
	"app/scope_mode.go":         1,
	"app/scratch.go":            3,
	"app/table_columns.go":      1,
	"app/task_lineage.go":       6,
	"app/task_threads.go":       6,
	"app/view_tabs.go":          1,
	"app/work_readiness.go":     1,
}

func schemaFieldNames(t *testing.T) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	type field struct {
		Name string `json:"name"`
	}
	files, err := filepath.Glob("data/nouns/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no noun files: %v", err)
	}
	for _, path := range files {
		var noun struct {
			Fields []field `json:"fields"`
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &noun); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		for _, f := range noun.Fields {
			names[f.Name] = true
		}
	}
	raw, err := os.ReadFile("data/universal_fields.json")
	if err != nil {
		t.Fatal(err)
	}
	var universal []field
	if err := json.Unmarshal(raw, &universal); err != nil {
		t.Fatal(err)
	}
	for _, f := range universal {
		names[f.Name] = true
	}
	return names
}

// isVerbHandler reports whether ft is func(core.State, core.Command) core.StepResult.
func isVerbHandler(ft *ast.FuncType) bool {
	sel := func(e ast.Expr) string {
		if s, ok := e.(*ast.SelectorExpr); ok {
			if x, ok := s.X.(*ast.Ident); ok {
				return x.Name + "." + s.Sel.Name
			}
		}
		return ""
	}
	if ft.Params == nil || ft.Results == nil || len(ft.Results.List) != 1 || sel(ft.Results.List[0].Type) != "core.StepResult" {
		return false
	}
	var types []string
	for _, p := range ft.Params.List {
		n := max(len(p.Names), 1)
		for range n {
			types = append(types, sel(p.Type))
		}
	}
	return len(types) == 2 && types[0] == "core.State" && types[1] == "core.Command"
}

var recordReads = map[string]bool{"Text": true, "Bool": true, "Int": true, "Float": true, "Field": true}

func schemaFieldHandlerFindings(t *testing.T) []hygieneFinding {
	t.Helper()
	names := schemaFieldNames(t)
	fset := token.NewFileSet()
	var findings []hygieneFinding
	for _, path := range nonTestGoFiles(t, "app") {
		seen := map[token.Pos]bool{}
		named := func(e ast.Expr) {
			lit, ok := e.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || seen[lit.Pos()] {
				return
			}
			if v, err := strconv.Unquote(lit.Value); err == nil && names[v] {
				seen[lit.Pos()] = true
				findings = append(findings, hygieneFinding{Rule: "schema-field-in-handler", File: path, Line: fset.Position(lit.Pos()).Line, Snippet: v})
			}
		}
		scan := func(body *ast.BlockStmt) {
			ast.Inspect(body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CompositeLit:
					if _, isMap := x.Type.(*ast.MapType); isMap {
						for _, el := range x.Elts {
							if kv, ok := el.(*ast.KeyValueExpr); ok {
								named(kv.Key)
							}
						}
					}
				case *ast.CallExpr:
					if s, ok := x.Fun.(*ast.SelectorExpr); ok && recordReads[s.Sel.Name] && len(x.Args) == 1 {
						named(x.Args[0])
					}
				}
				return true
			})
		}
		ast.Inspect(parseGoFile(t, fset, path), func(n ast.Node) bool {
			switch fn := n.(type) {
			case *ast.FuncDecl:
				if fn.Body != nil && isVerbHandler(fn.Type) {
					scan(fn.Body)
				}
			case *ast.FuncLit:
				if isVerbHandler(fn.Type) {
					scan(fn.Body)
				}
			}
			return true
		})
	}
	return findings
}
