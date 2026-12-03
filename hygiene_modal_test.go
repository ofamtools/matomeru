package matomeru_deps_test

import (
	"encoding/json"
	"go/ast"
	"go/token"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
)

// TestNoNormalBaseOnModalModes fails when a mode in app/modes.json reaches
// "normal" through its base chain without being a page mode
// (pageModesOnNormal). A modal mode on "normal" lets the page behind the
// modal take its keys (filter, tab switch, history), so its ceiling is zero:
// a modal's keys are its own binding rows.
func TestNoNormalBaseOnModalModes(t *testing.T) {
	b, err := os.ReadFile("app/modes.json")
	if err != nil {
		t.Fatal(err)
	}
	var modes []struct{ Name, Base string }
	if err := json.Unmarshal(b, &modes); err != nil {
		t.Fatalf("app/modes.json: %v", err)
	}
	base := map[string]string{}
	for _, m := range modes {
		base[m.Name] = m.Base
	}
	onNormal := func(name string) bool {
		for seen := 0; name != "" && seen <= len(modes); seen++ {
			if name = base[name]; name == "normal" {
				return true
			}
		}
		return false
	}
	for _, m := range modes {
		if onNormal(m.Name) && !slices.Contains(pageModesOnNormal, m.Name) {
			t.Errorf(`app/modes.json: mode %q inherits "normal": a modal mode declares its own keys (base "global" at most); only a page mode listed in pageModesOnNormal may`, m.Name)
		}
	}
	for _, name := range pageModesOnNormal {
		if !onNormal(name) {
			t.Errorf(`pageModesOnNormal lists %q, which does not inherit "normal": remove its entry`, name)
		}
	}
}

// customModalTypes returns the types in app/ that implement modal.Modal
// themselves: a Handle(core.Command) modal.Result method, or a
// `var _ modal.Modal = ...` assertion.
func customModalTypes(t *testing.T) []string {
	t.Helper()
	fset := token.NewFileSet()
	found := map[string]bool{}
	for _, path := range nonTestGoFiles(t, "app") {
		for _, decl := range parseGoFile(t, fset, path).Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if name := modalHandleReceiver(d); name != "" {
					found[name+" ("+path+")"] = true
				}
			case *ast.GenDecl:
				for _, name := range modalAssertions(d) {
					found[name+" ("+path+")"] = true
				}
			}
		}
	}
	out := make([]string, 0, len(found))
	for name := range found {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func isSelector(e ast.Expr, pkg, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}

func typeName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return typeName(x.X)
	case *ast.ParenExpr:
		return typeName(x.X)
	case *ast.Ident:
		return x.Name
	}
	return ""
}

// modalHandleReceiver returns the receiver type of a
// Handle(core.Command) modal.Result method, or "".
func modalHandleReceiver(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) != 1 || fd.Name.Name != "Handle" {
		return ""
	}
	params, results := fd.Type.Params, fd.Type.Results
	if params == nil || len(params.List) != 1 || !isSelector(params.List[0].Type, "core", "Command") {
		return ""
	}
	if results == nil || len(results.List) != 1 || !isSelector(results.List[0].Type, "modal", "Result") {
		return ""
	}
	return typeName(fd.Recv.List[0].Type)
}

// modalAssertions returns the types asserted as modal.Modal
// (var _ modal.Modal = (*T)(nil) or = &T{}).
func modalAssertions(gd *ast.GenDecl) []string {
	var out []string
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok || !isSelector(vs.Type, "modal", "Modal") {
			continue
		}
		for _, v := range vs.Values {
			switch x := v.(type) {
			case *ast.CallExpr: // (*T)(nil)
				out = append(out, typeName(x.Fun))
			case *ast.UnaryExpr: // &T{}
				if lit, ok := x.X.(*ast.CompositeLit); ok {
					out = append(out, typeName(lit.Type))
				}
			case *ast.CompositeLit:
				out = append(out, typeName(x.Type))
			}
		}
	}
	return slices.DeleteFunc(out, func(s string) bool { return s == "" })
}

// TestNoCustomModals locks the number of modal.Modal implementations in app/.
// The modal is one container, modal.NewContent, that takes content
// ([]ui.ViewNode): a new modal passes it content and never implements
// modal.Modal again. The ceiling only shrinks, to zero.
func TestNoCustomModals(t *testing.T) {
	types := customModalTypes(t)
	switch count := len(types); {
	case count > customModalCeiling:
		t.Errorf("%d types in app/ implement modal.Modal (ceiling %d): open the modal with modal.NewContent(modal.ContentSpec{...}) and give it content, do not write a new modal type\n  %s",
			count, customModalCeiling, strings.Join(types, "\n  "))
	case count < customModalCeiling:
		t.Errorf("%d types in app/ implement modal.Modal, under the ceiling of %d: lower customModalCeiling to %d", count, customModalCeiling, count)
	}
}
