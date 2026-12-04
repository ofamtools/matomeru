package matomeru_deps_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"ofam.dev/matomeru/app"
	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/traits"
	"ofam.dev/ochazuke/ui"
)

const (
	ruleIdentityKindModal   = "identity.kind_modal"
	ruleIdentityActivePage  = "identity.active_page"
	ruleIdentityFocusRegion = "identity.focus_region_id"
	ruleReuseCustomFilter   = "reuse.custom_filter"
	ruleReuseRawNounFormat  = "reuse.raw_noun_format"
	ruleReuseModalChrome    = "reuse.custom_modal_chrome"
	ruleComplexityCyclo     = "complexity.cyclomatic"

	categoryIdentityDispatch = "Identity Dispatch"
	categoryParallelReimpl   = "Parallel Reimplementation"
	categoryCyclomatic       = "Cyclomatic Complexity"

	reusableKindModal   = "Schema properties, data.Presentations, modal.Stack, or binding when-guards over Facts"
	reusableActivePage  = "ViewNode.Filter, traits.* scopes, Facts, or declarative page/view metadata"
	reusableFocusRegion = "ViewNode.ByID, ViewNode.Filter, ViewNode.Traits, Facts, or ochazuke focus/layout engine"
	reusableFilter      = "traits.Filterable + ViewNode.Filter + traits.CompileMultiTerm"
	reusableRawNoun     = "data.Presentations (chip/inline/row/card/detail), core.Ref, or typed composite keys"
	reusableModalChrome = "ochazuke/widgets/modal.Frame (BuildOverlay / FitHeightOverlay) + modal.Stack"
	reusableCyclomatic  = "Decompose into pure data tables, declarative bindings/traits, or small cohesive helpers (cap <= 12)"

	maxCyclomaticComplexity = 12
)

type hygieneFinding struct {
	Rule     string `json:"rule"`
	Category string `json:"category"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Func     string `json:"func"`
	Detail   string `json:"detail"`
	Snippet  string `json:"snippet"`
	Reusable string `json:"reusable"`
	Severity string `json:"severity"` // "ratcheted" or "blocked"
	Value    int    `json:"value,omitempty"`
	Cap      int    `json:"cap,omitempty"`
}

var forbiddenFilenameRe = regexp.MustCompile(`(?i)(^|_)(wave|sprint|phase|milestone)[a-z0-9]*(_|\.go$)`)

func walkRepoGoFiles(t *testing.T, includeTests bool, fn func(relPath string)) {
	t.Helper()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".worktrees", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		if !includeTests && strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		fn(filepath.ToSlash(path))
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
}

func countLines(t *testing.T, path string) int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	n := 0
	for sc.Scan() {
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	return n
}

func readSourceLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return strings.Split(string(b), "\n")
}

func lineSnippet(lines []string, line int) string {
	if line < 1 || line > len(lines) {
		return ""
	}
	s := strings.TrimSpace(lines[line-1])
	rs := []rune(s)
	if len(rs) > 120 {
		return string(rs[:117]) + "..."
	}
	return s
}

func recvTypeName(expr ast.Expr) string {
	switch x := expr.(type) {
	case *ast.StarExpr:
		return recvTypeName(x.X)
	case *ast.Ident:
		return x.Name
	case *ast.IndexExpr:
		return recvTypeName(x.X)
	case *ast.IndexListExpr:
		return recvTypeName(x.X)
	case *ast.SelectorExpr:
		return x.Sel.Name
	default:
		return "?"
	}
}

func funcDeclName(fd *ast.FuncDecl) string {
	if fd == nil {
		return ""
	}
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	return fmt.Sprintf("(%s).%s", recvTypeName(fd.Recv.List[0].Type), fd.Name.Name)
}

func declContextName(decl ast.Decl) string {
	if fd, ok := decl.(*ast.FuncDecl); ok {
		return funcDeclName(fd)
	}
	return ""
}

// TestDomainFilenames enforces that every Go source and test file is named
// after its domain responsibility rather than a sprint, phase, milestone, or wave.
func TestDomainFilenames(t *testing.T) {
	scanned := 0
	walkRepoGoFiles(t, true, func(rel string) {
		scanned++
		base := filepath.Base(rel)
		if forbiddenFilenameRe.MatchString(base) {
			t.Errorf("%s: filename %q uses a forbidden sprint/phase/wave/milestone name; rename after its domain responsibility", rel, base)
		}
	})
	if scanned == 0 {
		t.Fatal("no Go files scanned")
	}
}

// TestNoGodFiles enforces a strict < 1,000-line ceiling on every non-test Go
// file in app/ and views/ (zero exceptions) and tight per-file ratchets on the
// few existing non-UI files above 1,000 lines.
func TestNoGodFiles(t *testing.T) {
	const defaultLimit = 1000
	for rel := range legacyCeilings {
		if strings.HasPrefix(rel, "app/") || strings.HasPrefix(rel, "views/") {
			t.Fatalf("legacyCeilings must not exempt UI file %q", rel)
		}
	}

	seen := map[string]bool{}
	scanned := 0
	walkRepoGoFiles(t, false, func(rel string) {
		scanned++
		seen[rel] = true
		lines := countLines(t, rel)
		if limit, ok := legacyCeilings[rel]; ok {
			if lines > limit {
				t.Errorf("%s has %d lines (ratchet ceiling %d); split it instead of growing a large file", rel, lines, limit)
			}
			if lines < defaultLimit {
				t.Errorf("%s has %d lines, under the %d-line limit: remove its stale legacy ceiling", rel, lines, defaultLimit)
			}
			return
		}
		if lines >= defaultLimit {
			t.Errorf("%s has %d lines (must be strictly < %d lines)", rel, lines, defaultLimit)
		}
	})
	if scanned == 0 {
		t.Fatal("no non-test Go files scanned")
	}
	for rel := range legacyCeilings {
		if !seen[rel] {
			t.Errorf("legacyCeilings lists %s, which is gone: remove its entry", rel)
		}
	}
}

var modalIdentRe = regexp.MustCompile(`^modal[A-Z]`)

func isKindSelector(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Kind"
}

func isModalIDExpr(expr ast.Expr) bool {
	switch x := expr.(type) {
	case *ast.Ident:
		low := strings.ToLower(x.Name)
		return low == "modalid" || low == "modal"
	case *ast.CallExpr:
		if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Modal" {
			return true
		}
	case *ast.SelectorExpr:
		if x.Sel.Name == "ID" {
			if id, ok := x.X.(*ast.Ident); ok && (id.Name == "m" || strings.Contains(strings.ToLower(id.Name), "modal")) {
				return true
			}
		}
	}
	return false
}

// TestViewLayerPurity enforces that app/view.go stays free of modal switches,
// modal* identifiers, and per-noun conditionals, and that views/*.go stays free
// of .Kind switches and per-noun data.Kind* references outside dedicated widget helpers.
func TestViewLayerPurity(t *testing.T) {
	fset := token.NewFileSet()

	// 1. Check app/view.go.
	viewFile, err := parser.ParseFile(fset, "app/view.go", nil, 0)
	if err != nil {
		t.Fatalf("parse app/view.go: %v", err)
	}
	viewAllowed := map[string]map[string]bool{
		"panesSpace": {"KindPane": true, "KindPage": true},
		"termLines":  {"KindPane": true},
	}
	for _, decl := range viewFile.Decls {
		fnName := ""
		if fd, ok := decl.(*ast.FuncDecl); ok {
			fnName = fd.Name.Name
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Ident:
				if modalIdentRe.MatchString(x.Name) {
					pos := fset.Position(x.Pos())
					t.Errorf("app/view.go:%d: forbidden modal identifier %q; render modals through modal.Stack", pos.Line, x.Name)
				}
			case *ast.SwitchStmt:
				if x.Tag != nil {
					if isModalIDExpr(x.Tag) {
						pos := fset.Position(x.Pos())
						t.Errorf("app/view.go:%d: forbidden switch over modal ID", pos.Line)
					}
					if isKindSelector(x.Tag) {
						pos := fset.Position(x.Pos())
						t.Errorf("app/view.go:%d: forbidden switch over .Kind", pos.Line)
					}
				}
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && id.Name == "data" && strings.HasPrefix(x.Sel.Name, "Kind") {
					if !viewAllowed[fnName][x.Sel.Name] {
						pos := fset.Position(x.Pos())
						t.Errorf("app/view.go:%d (%s): forbidden data.%s reference outside chrome allowlist", pos.Line, fnName, x.Sel.Name)
					}
				}
			}
			return true
		})
	}

	// 2. Check views/*.go (non-test).
	entries, err := os.ReadDir("views")
	if err != nil {
		t.Fatalf("read views/: %v", err)
	}
	// Dedicated single-widget helpers may reference their own widget noun;
	// generic presenters (views.go, show.go, style.go, tree.go, outline.go, and
	// any future file) must have ZERO data.Kind* references.
	viewsWidgetAllow := map[string]map[string]bool{
		"site.go": {"KindPane": true, "KindPage": true},
	}
	scanned := 0
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		scanned++
		path := filepath.Join("views", name)
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		allowed := viewsWidgetAllow[name]
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SwitchStmt:
				if x.Tag != nil && isKindSelector(x.Tag) {
					pos := fset.Position(x.Pos())
					t.Errorf("%s:%d: forbidden switch over .Kind in views/", path, pos.Line)
				}
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && id.Name == "data" && strings.HasPrefix(x.Sel.Name, "Kind") {
					if !allowed[x.Sel.Name] {
						pos := fset.Position(x.Pos())
						t.Errorf("%s:%d: forbidden data.%s reference in views/", path, pos.Line, x.Sel.Name)
					}
				}
			}
			return true
		})
	}
	if scanned == 0 {
		t.Fatal("no non-test Go files scanned in views/")
	}
}

// nonTestGoFiles lists the non-test Go files directly in dir, as repo-relative
// slash paths.
func nonTestGoFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s/: %v", dir, err)
	}
	var out []string
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		out = append(out, dir+"/"+name)
	}
	if len(out) == 0 {
		t.Fatalf("no non-test Go files scanned in %s/", dir)
	}
	sort.Strings(out)
	return out
}

func parseGoFile(t *testing.T, fset *token.FileSet, path string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return f
}

// dataSelector returns the name selected from the data package ("Store" for
// data.Store), or "".
func dataSelector(expr ast.Expr) string {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if id, ok := sel.X.(*ast.Ident); ok && id.Name == "data" {
		return sel.Sel.Name
	}
	return ""
}

// mentionsStore reports whether a field list of the data package names the
// Store type.
func mentionsStore(fields *ast.FieldList) bool {
	found := false
	if fields == nil {
		return false
	}
	ast.Inspect(fields, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "Store" {
			found = true
		}
		return !found
	})
	return found
}

// dataStoreFuncs are the data package's exported functions that take or
// return a Store: calling one is a way to hold a store.
func dataStoreFuncs(t *testing.T) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	out := map[string]bool{}
	for _, path := range nonTestGoFiles(t, "data") {
		for _, decl := range parseGoFile(t, fset, path).Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Recv != nil || !fd.Name.IsExported() {
				continue
			}
			if mentionsStore(fd.Type.Params) || mentionsStore(fd.Type.Results) {
				out[fd.Name.Name] = true
			}
		}
	}
	if !out["Open"] {
		t.Fatal("data.Open was not found among the data functions that return a Store")
	}
	return out
}

// TestViewsNoStore enforces that presenters draw from preloaded value
// objects: no non-test file in views/ may name data.Store (in a parameter, a
// struct field, a variable or a conversion), call a data function that takes
// or returns one, or read a Store field off another value. The ceiling is
// zero; load a snapshot in data/ and pass it in.
func TestViewsNoStore(t *testing.T) {
	storeFuncs := dataStoreFuncs(t)
	fset := token.NewFileSet()
	for _, path := range nonTestGoFiles(t, "views") {
		f := parseGoFile(t, fset, path)
		called := map[*ast.SelectorExpr]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			line := func() int { return fset.Position(n.Pos()).Line }
			switch x := n.(type) {
			case *ast.CallExpr:
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
					called[sel] = true
				}
			case *ast.Field:
				for _, name := range x.Names {
					if name.Name == "Store" {
						t.Errorf("%s:%d: forbidden Store field in views/", path, line())
					}
				}
			case *ast.SelectorExpr:
				switch name := dataSelector(x); {
				case name == "Store":
					t.Errorf("%s:%d: forbidden data.Store reference in views/", path, line())
				case storeFuncs[name]:
					t.Errorf("%s:%d: forbidden data.%s (it takes or returns a store) in views/", path, line(), name)
				case name == "" && x.Sel.Name == "Store" && !called[x]:
					t.Errorf("%s:%d: forbidden read of a .Store field in views/", path, line())
				}
			}
			return true
		})
	}
}

func isDataKind(expr ast.Expr) bool {
	return strings.HasPrefix(dataSelector(expr), "Kind")
}

func isModalCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Modal"
}

// identityChecks returns detailed findings for special-case conditionals in a
// file: comparisons (== or !=) and switch cases against a data.Kind* noun, and
// comparisons and switch cases on which modal is open (x.Modal()).
func identityChecks(fset *token.FileSet, path string, f *ast.File, lines []string) []hygieneFinding {
	var out []hygieneFinding
	add := func(pos token.Pos, fnName, detail string) {
		ln := fset.Position(pos).Line
		out = append(out, hygieneFinding{
			Rule:     ruleIdentityKindModal,
			Category: categoryIdentityDispatch,
			File:     path,
			Line:     ln,
			Func:     fnName,
			Detail:   detail,
			Snippet:  lineSnippet(lines, ln),
			Reusable: reusableKindModal,
		})
	}
	for _, decl := range f.Decls {
		fnName := declContextName(decl)
		ast.Inspect(decl, func(node ast.Node) bool {
			switch x := node.(type) {
			case *ast.BinaryExpr:
				if x.Op != token.EQL && x.Op != token.NEQ {
					return true
				}
				if isDataKind(x.X) || isDataKind(x.Y) {
					kindName := dataSelector(x.X)
					if !strings.HasPrefix(kindName, "Kind") {
						kindName = dataSelector(x.Y)
					}
					add(x.Pos(), fnName, fmt.Sprintf("comparison against data.%s", kindName))
				}
				if isModalCall(x.X) || isModalCall(x.Y) {
					add(x.Pos(), fnName, "comparison against Modal()")
				}
			case *ast.SwitchStmt:
				onModal := x.Tag != nil && isModalCall(x.Tag)
				for _, stmt := range x.Body.List {
					cc := stmt.(*ast.CaseClause)
					for _, expr := range cc.List {
						if isDataKind(expr) {
							add(expr.Pos(), fnName, fmt.Sprintf("switch case data.%s", dataSelector(expr)))
						} else if onModal {
							add(expr.Pos(), fnName, "switch case on Modal()")
						}
					}
				}
			}
			return true
		})
	}
	return out
}

func scanIdentityKindModal(t *testing.T) []hygieneFinding {
	t.Helper()
	fset := token.NewFileSet()
	var all []hygieneFinding
	for _, dir := range []string{"views", "app"} {
		for _, path := range nonTestGoFiles(t, dir) {
			f := parseGoFile(t, fset, path)
			lines := readSourceLines(t, path)
			all = append(all, identityChecks(fset, path, f, lines)...)
		}
	}
	return annotateFileSeverity(all, specialCaseCeilings)
}

// TestNoSpecialCaseConditionals is the shrink-only ratchet on per-noun
// (data.Kind*) and per-modal (x.Modal() == "...") branches in the generic
// layers. Declare the behaviour as data (a schema property, a binding guard
// over a fact) instead of adding a branch.
func TestNoSpecialCaseConditionals(t *testing.T) {
	for file := range specialCaseCeilings {
		if strings.HasPrefix(file, "views/") || file == "app/view.go" || file == "app/modals.go" {
			t.Fatalf("specialCaseCeilings must not exempt generic file %q", file)
		}
	}
	assertFileRatchet(
		t,
		[]string{"views", "app"},
		scanIdentityKindModal(t),
		specialCaseCeilings,
		"specialCaseCeilings",
		"data.Kind*/Modal() identity checks; express the case as data instead of a branch",
	)
}

func isActivePageSelector(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "ActivePage"
}

func isSpaceConstName(name string) bool {
	return strings.HasPrefix(name, "Space") && len(name) > len("Space") && unicode.IsUpper(rune(name[len("Space")]))
}

func spaceIdentName(expr ast.Expr) string {
	switch x := expr.(type) {
	case *ast.Ident:
		if isSpaceConstName(x.Name) {
			return x.Name
		}
	case *ast.SelectorExpr:
		if isSpaceConstName(x.Sel.Name) {
			return x.Sel.Name
		}
	}
	return ""
}

func activePageChecks(fset *token.FileSet, path string, f *ast.File, lines []string) []hygieneFinding {
	var out []hygieneFinding
	add := func(pos token.Pos, fnName, detail string) {
		ln := fset.Position(pos).Line
		out = append(out, hygieneFinding{
			Rule:     ruleIdentityActivePage,
			Category: categoryIdentityDispatch,
			File:     path,
			Line:     ln,
			Func:     fnName,
			Detail:   detail,
			Snippet:  lineSnippet(lines, ln),
			Reusable: reusableActivePage,
		})
	}
	for _, decl := range f.Decls {
		fnName := declContextName(decl)
		ast.Inspect(decl, func(node ast.Node) bool {
			switch x := node.(type) {
			case *ast.BinaryExpr:
				if x.Op != token.EQL && x.Op != token.NEQ {
					return true
				}
				ap := isActivePageSelector(x.X) || isActivePageSelector(x.Y)
				sp := spaceIdentName(x.X)
				if sp == "" {
					sp = spaceIdentName(x.Y)
				}
				switch {
				case ap && sp != "":
					add(x.Pos(), fnName, fmt.Sprintf("ActivePage comparison against %s", sp))
				case ap:
					add(x.Pos(), fnName, "comparison on .ActivePage")
				case sp != "":
					add(x.Pos(), fnName, fmt.Sprintf("comparison against %s", sp))
				}
			case *ast.SwitchStmt:
				onActivePage := x.Tag != nil && isActivePageSelector(x.Tag)
				for _, stmt := range x.Body.List {
					cc := stmt.(*ast.CaseClause)
					if len(cc.List) == 0 {
						continue
					}
					if onActivePage {
						add(cc.Pos(), fnName, "switch case on .ActivePage")
						continue
					}
					for _, expr := range cc.List {
						if sp := spaceIdentName(expr); sp != "" {
							add(expr.Pos(), fnName, fmt.Sprintf("switch case %s", sp))
						}
					}
				}
			}
			return true
		})
	}
	return out
}

func scanActivePageDispatch(t *testing.T) []hygieneFinding {
	t.Helper()
	fset := token.NewFileSet()
	var all []hygieneFinding
	for _, dir := range []string{"views", "app"} {
		for _, path := range nonTestGoFiles(t, dir) {
			f := parseGoFile(t, fset, path)
			lines := readSourceLines(t, path)
			all = append(all, activePageChecks(fset, path, f, lines)...)
		}
	}
	return annotateFileSeverity(all, activePageCeilings)
}

// TestNoActivePageDispatch enforces a strict zero ceiling in views/ and all new
// app/ files, and a shrink-only ratchet on existing app/ files for .ActivePage
// and Space* dispatch branches.
func TestNoActivePageDispatch(t *testing.T) {
	for file := range activePageCeilings {
		if strings.HasPrefix(file, "views/") {
			t.Fatalf("activePageCeilings must not exempt views/ file %q", file)
		}
	}
	assertFileRatchet(
		t,
		[]string{"views", "app"},
		scanActivePageDispatch(t),
		activePageCeilings,
		"activePageCeilings",
		".ActivePage/Space* dispatch checks; use ViewNode.Filter, traits.* scopes, Facts, or declarative page/view metadata",
	)
}

var focusRegionIDNames = map[string]bool{
	"FocusID":  true,
	"focusID":  true,
	"Focus":    true,
	"region":   true,
	"Region":   true,
	"targetID": true,
	"TargetID": true,
	"ownerID":  true,
	"listID":   true,
}

var hardcodedContainerIDs = map[string]bool{
	"project.nav":     true,
	"site.toc":        true,
	"work.table":      true,
	"outline.tree":    true,
	"project.outline": true,
	"project.panes":   true,
	"project.lanes":   true,
}

func focusOrRegionName(expr ast.Expr) string {
	switch x := expr.(type) {
	case *ast.Ident:
		if focusRegionIDNames[x.Name] {
			return x.Name
		}
	case *ast.SelectorExpr:
		if focusRegionIDNames[x.Sel.Name] {
			return x.Sel.Name
		}
	case *ast.CallExpr:
		if len(x.Args) != 0 {
			return ""
		}
		switch fn := x.Fun.(type) {
		case *ast.Ident:
			if focusRegionIDNames[fn.Name] {
				return fn.Name + "()"
			}
		case *ast.SelectorExpr:
			if focusRegionIDNames[fn.Sel.Name] {
				return fn.Sel.Name + "()"
			}
		}
	}
	return ""
}

func nonEmptyStringLit(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(lit.Value)
	if err != nil || val == "" {
		return "", false
	}
	return val, true
}

func isHardcodedContainerLit(expr ast.Expr, allowDottedPrefix bool) (string, bool) {
	val, ok := nonEmptyStringLit(expr)
	if !ok {
		return "", false
	}
	if hardcodedContainerIDs[val] {
		return val, true
	}
	if allowDottedPrefix && hardcodedContainerIDs[strings.TrimSuffix(val, ".")] {
		return val, true
	}
	return "", false
}

func focusRegionIDChecks(fset *token.FileSet, path string, f *ast.File, lines []string) []hygieneFinding {
	var out []hygieneFinding
	add := func(pos token.Pos, fnName, detail string) {
		ln := fset.Position(pos).Line
		out = append(out, hygieneFinding{
			Rule:     ruleIdentityFocusRegion,
			Category: categoryIdentityDispatch,
			File:     path,
			Line:     ln,
			Func:     fnName,
			Detail:   detail,
			Snippet:  lineSnippet(lines, ln),
			Reusable: reusableFocusRegion,
		})
	}
	for _, decl := range f.Decls {
		fnName := declContextName(decl)
		ast.Inspect(decl, func(node ast.Node) bool {
			switch x := node.(type) {
			case *ast.BinaryExpr:
				if x.Op != token.EQL && x.Op != token.NEQ {
					return true
				}
				if name := focusOrRegionName(x.X); name != "" {
					if val, ok := nonEmptyStringLit(x.Y); ok {
						add(x.Pos(), fnName, fmt.Sprintf("%s compared against %q", name, val))
						return true
					}
				}
				if name := focusOrRegionName(x.Y); name != "" {
					if val, ok := nonEmptyStringLit(x.X); ok {
						add(x.Pos(), fnName, fmt.Sprintf("%s compared against %q", name, val))
						return true
					}
				}
				if val, ok := isHardcodedContainerLit(x.X, false); ok {
					add(x.Pos(), fnName, fmt.Sprintf("comparison against container ID %q", val))
				} else if val, ok := isHardcodedContainerLit(x.Y, false); ok {
					add(x.Pos(), fnName, fmt.Sprintf("comparison against container ID %q", val))
				}
			case *ast.SwitchStmt:
				onFocus := ""
				if x.Tag != nil {
					onFocus = focusOrRegionName(x.Tag)
				}
				for _, stmt := range x.Body.List {
					cc := stmt.(*ast.CaseClause)
					for _, expr := range cc.List {
						if onFocus != "" {
							if val, ok := nonEmptyStringLit(expr); ok {
								add(expr.Pos(), fnName, fmt.Sprintf("switch case %q on %s", val, onFocus))
								continue
							}
						}
						if val, ok := isHardcodedContainerLit(expr, false); ok {
							add(expr.Pos(), fnName, fmt.Sprintf("switch case container ID %q", val))
						}
					}
				}
			case *ast.CallExpr:
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if !ok || len(x.Args) != 2 {
					return true
				}
				pkg, ok := sel.X.(*ast.Ident)
				if !ok || pkg.Name != "strings" {
					return true
				}
				switch sel.Sel.Name {
				case "HasPrefix", "HasSuffix", "Contains":
					if name := focusOrRegionName(x.Args[0]); name != "" {
						if val, ok := nonEmptyStringLit(x.Args[1]); ok {
							add(x.Pos(), fnName, fmt.Sprintf("strings.%s(%s, %q)", sel.Sel.Name, name, val))
							return true
						}
					}
					if val, ok := isHardcodedContainerLit(x.Args[1], true); ok {
						add(x.Pos(), fnName, fmt.Sprintf("strings.%s against container ID %q", sel.Sel.Name, val))
					}
				}
			}
			return true
		})
	}
	return out
}

func scanFocusOrRegionIDDispatch(t *testing.T) []hygieneFinding {
	t.Helper()
	fset := token.NewFileSet()
	var all []hygieneFinding
	for _, dir := range []string{"views", "app"} {
		for _, path := range nonTestGoFiles(t, dir) {
			f := parseGoFile(t, fset, path)
			lines := readSourceLines(t, path)
			all = append(all, focusRegionIDChecks(fset, path, f, lines)...)
		}
	}
	return annotateFileSeverity(all, focusRegionIDCeilings)
}

// TestNoFocusOrRegionIDDispatch enforces a strict zero ceiling in views/ and
// all new app/ files, and a shrink-only ratchet on existing app/ files for
// hardcoded focus/region/container string-ID dispatch.
func TestNoFocusOrRegionIDDispatch(t *testing.T) {
	for file := range focusRegionIDCeilings {
		if strings.HasPrefix(file, "views/") {
			t.Fatalf("focusRegionIDCeilings must not exempt views/ file %q", file)
		}
	}
	assertFileRatchet(
		t,
		[]string{"views", "app"},
		scanFocusOrRegionIDDispatch(t),
		focusRegionIDCeilings,
		"focusRegionIDCeilings",
		"focus/region/container string-ID dispatch checks; use ViewNode.ByID, ViewNode.Filter, ViewNode.Traits, Facts, or ochazuke focus/layout engine",
	)
}

var canonicalFilterFields = map[string]bool{
	"Filter":       true,
	"FilterField":  true,
	"FilterSpec":   true,
	"MatchMode":    true,
	"filters":      true,
	"filterTarget": true,
	"filterSpec":   true,
	"filterModes":  true,
}

func isAdhocFilterFieldName(name string) bool {
	if canonicalFilterFields[name] {
		return false
	}
	return strings.HasSuffix(name, "Filter") ||
		strings.HasSuffix(name, "Filters") ||
		strings.HasSuffix(name, "MatchMode") ||
		strings.HasSuffix(name, "MatchModes")
}

func exprContainsStringsToLower(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "strings" && sel.Sel.Name == "ToLower" {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func stmtHasFilterRegistration(node ast.Node) bool {
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			name := sel.Sel.Name
			if strings.HasPrefix(name, "register") || name == "Register" || name == "Unregister" {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func parallelFilterChecks(fset *token.FileSet, path string, f *ast.File, lines []string) []hygieneFinding {
	var out []hygieneFinding
	add := func(pos token.Pos, fnName, detail string) {
		ln := fset.Position(pos).Line
		out = append(out, hygieneFinding{
			Rule:     ruleReuseCustomFilter,
			Category: categoryParallelReimpl,
			File:     path,
			Line:     ln,
			Func:     fnName,
			Detail:   detail,
			Snippet:  lineSnippet(lines, ln),
			Reusable: reusableFilter,
		})
	}
	for _, decl := range f.Decls {
		// (a) Ad-hoc struct fields ending in Filter / Filters / MatchMode(s).
		if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.TYPE {
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok || st.Fields == nil {
					continue
				}
				for _, field := range st.Fields.List {
					for _, ident := range field.Names {
						if isAdhocFilterFieldName(ident.Name) {
							add(ident.Pos(), "type "+ts.Name.Name, fmt.Sprintf("ad-hoc filter field %s.%s", ts.Name.Name, ident.Name))
						}
					}
				}
			}
		}

		fnName := declContextName(decl)
		if fd, ok := decl.(*ast.FuncDecl); ok {
			// (c) Whitelist registration functions syncFilterRegistry and filterTable.
			if fd.Name.Name == "filterTable" {
				add(fd.Pos(), fnName, "ad-hoc filterTable whitelist resolver")
			}
			if fd.Name.Name == "syncFilterRegistry" && fd.Body != nil {
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					switch stmt := n.(type) {
					case *ast.IfStmt:
						if stmtHasFilterRegistration(stmt) {
							add(stmt.Pos(), fnName, "syncFilterRegistry whitelist if-branch")
						}
					case *ast.ForStmt:
						if stmtHasFilterRegistration(stmt) {
							add(stmt.Pos(), fnName, "syncFilterRegistry whitelist for-branch")
						}
					case *ast.RangeStmt:
						if stmtHasFilterRegistration(stmt) {
							add(stmt.Pos(), fnName, "syncFilterRegistry whitelist range-branch")
						}
					}
					return true
				})
			}
		}

		// (b) Ad-hoc case-insensitive substring matching or regexp.Compile.
		ast.Inspect(decl, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if pkg.Name == "strings" && sel.Sel.Name == "Contains" && len(call.Args) == 2 {
				if exprContainsStringsToLower(call.Args[0]) || exprContainsStringsToLower(call.Args[1]) {
					add(call.Pos(), fnName, "ad-hoc case-insensitive strings.Contains(strings.ToLower(...))")
				}
			}
			if pkg.Name == "regexp" && sel.Sel.Name == "Compile" {
				add(call.Pos(), fnName, "ad-hoc regexp.Compile in UI layer")
			}
			return true
		})
	}
	return out
}

func scanParallelFilterReimpl(t *testing.T) []hygieneFinding {
	t.Helper()
	fset := token.NewFileSet()
	var all []hygieneFinding
	for _, dir := range []string{"views", "app"} {
		for _, path := range nonTestGoFiles(t, dir) {
			f := parseGoFile(t, fset, path)
			lines := readSourceLines(t, path)
			all = append(all, parallelFilterChecks(fset, path, f, lines)...)
		}
	}
	return annotateFileSeverity(all, parallelFilterCeilings)
}

// TestNoParallelFilterReimpl catches ad-hoc filter state, case-insensitive
// substring matching, regexp.Compile, and whitelist registration helpers in
// app/ and views/.
func TestNoParallelFilterReimpl(t *testing.T) {
	assertFileRatchet(
		t,
		[]string{"views", "app"},
		scanParallelFilterReimpl(t),
		parallelFilterCeilings,
		"parallelFilterCeilings",
		"parallel filter reimplementations; use traits.Filterable + ViewNode.Filter + traits.CompileMultiTerm",
	)
}

var rawNounPrefixes = []string{
	"task:", "lane:", "project:", "pane:", "note:", "doc:", "document:",
	"question:", "page:", "screen:", "noun:", "section:", "thread:",
	"queue:", "command:", "context:", "worktree:",
}

func isWordChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func matchRawNounPrefix(val string, anywhere bool) (string, bool) {
	for _, prefix := range rawNounPrefixes {
		if strings.HasPrefix(val, prefix) {
			return prefix, true
		}
		if anywhere {
			search := val
			offset := 0
			for {
				idx := strings.Index(search, prefix)
				if idx < 0 {
					break
				}
				absIdx := offset + idx
				if absIdx == 0 || !isWordChar(val[absIdx-1]) {
					return prefix, true
				}
				offset = absIdx + len(prefix)
				search = val[offset:]
			}
		}
	}
	return "", false
}

func rawNounPrefixLit(expr ast.Expr, anywhere bool) (string, bool) {
	val, ok := nonEmptyStringLit(expr)
	if !ok {
		return "", false
	}
	return matchRawNounPrefix(val, anywhere)
}

func rawNounFormatChecks(fset *token.FileSet, path string, f *ast.File, lines []string) []hygieneFinding {
	var out []hygieneFinding
	add := func(pos token.Pos, fnName, detail string) {
		ln := fset.Position(pos).Line
		out = append(out, hygieneFinding{
			Rule:     ruleReuseRawNounFormat,
			Category: categoryParallelReimpl,
			File:     path,
			Line:     ln,
			Func:     fnName,
			Detail:   detail,
			Snippet:  lineSnippet(lines, ln),
			Reusable: reusableRawNoun,
		})
	}
	for _, decl := range f.Decls {
		fnName := declContextName(decl)
		ast.Inspect(decl, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BinaryExpr:
				if x.Op != token.ADD && x.Op != token.EQL && x.Op != token.NEQ {
					return true
				}
				if p, ok := rawNounPrefixLit(x.X, false); ok {
					add(x.X.Pos(), fnName, fmt.Sprintf("raw noun prefix %q in %s expression", p, x.Op))
				}
				if p, ok := rawNounPrefixLit(x.Y, false); ok {
					add(x.Y.Pos(), fnName, fmt.Sprintf("raw noun prefix %q in %s expression", p, x.Op))
				}
			case *ast.CallExpr:
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkg, ok := sel.X.(*ast.Ident)
				if !ok {
					return true
				}
				if pkg.Name == "strings" && (sel.Sel.Name == "HasPrefix" || sel.Sel.Name == "TrimPrefix" || sel.Sel.Name == "Split") {
					for _, arg := range x.Args {
						if p, ok := rawNounPrefixLit(arg, false); ok {
							add(arg.Pos(), fnName, fmt.Sprintf("raw noun prefix %q in strings.%s", p, sel.Sel.Name))
						}
					}
				}
				if pkg.Name == "fmt" && sel.Sel.Name == "Sprintf" && len(x.Args) > 0 {
					if p, ok := rawNounPrefixLit(x.Args[0], true); ok {
						add(x.Args[0].Pos(), fnName, fmt.Sprintf("raw noun prefix %q in fmt.Sprintf", p))
					}
					for _, arg := range x.Args[1:] {
						if p, ok := rawNounPrefixLit(arg, false); ok {
							add(arg.Pos(), fnName, fmt.Sprintf("raw noun prefix %q in fmt.Sprintf arg", p))
						}
					}
				}
			}
			return true
		})
	}
	return out
}

func scanRawNounPrefixFormatting(t *testing.T) []hygieneFinding {
	t.Helper()
	fset := token.NewFileSet()
	var all []hygieneFinding
	for _, dir := range []string{"views", "app"} {
		for _, path := range nonTestGoFiles(t, dir) {
			f := parseGoFile(t, fset, path)
			lines := readSourceLines(t, path)
			all = append(all, rawNounFormatChecks(fset, path, f, lines)...)
		}
	}
	return annotateFileSeverity(all, rawNounFormatCeilings)
}

// TestNoRawNounPrefixFormatting catches hand-rolled colon-prefixed noun and
// composite-ID strings in app/ and views/.
func TestNoRawNounPrefixFormatting(t *testing.T) {
	assertFileRatchet(
		t,
		[]string{"views", "app"},
		scanRawNounPrefixFormatting(t),
		rawNounFormatCeilings,
		"rawNounFormatCeilings",
		"raw noun/composite-ID prefix formatting; use data.Presentations, core.Ref, or typed composite keys",
	)
}

func isUIKindOverlay(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "KindOverlay" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "ui"
}

func parallelModalChromeChecks(fset *token.FileSet, path string, f *ast.File, lines []string) []hygieneFinding {
	var out []hygieneFinding
	add := func(pos token.Pos, fnName, detail string) {
		ln := fset.Position(pos).Line
		out = append(out, hygieneFinding{
			Rule:     ruleReuseModalChrome,
			Category: categoryParallelReimpl,
			File:     path,
			Line:     ln,
			Func:     fnName,
			Detail:   detail,
			Snippet:  lineSnippet(lines, ln),
			Reusable: reusableModalChrome,
		})
	}
	for _, decl := range f.Decls {
		fnName := declContextName(decl)
		ast.Inspect(decl, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.KeyValueExpr:
				if isUIKindOverlay(x.Value) {
					add(x.Pos(), fnName, "direct ui.KindOverlay construction")
				}
			case *ast.AssignStmt:
				for _, rhs := range x.Rhs {
					if isUIKindOverlay(rhs) {
						add(rhs.Pos(), fnName, "direct ui.KindOverlay assignment")
					}
				}
			}
			return true
		})
	}
	return out
}

func scanParallelModalChrome(t *testing.T) []hygieneFinding {
	t.Helper()
	fset := token.NewFileSet()
	var all []hygieneFinding
	for _, dir := range []string{"views", "app"} {
		for _, path := range nonTestGoFiles(t, dir) {
			f := parseGoFile(t, fset, path)
			lines := readSourceLines(t, path)
			all = append(all, parallelModalChromeChecks(fset, path, f, lines)...)
		}
	}
	return annotateFileSeverity(all, parallelModalChromeCeilings)
}

// TestNoParallelModalChrome catches direct construction of ui.KindOverlay in
// app/ and views/ instead of delegating to ochazuke/widgets/modal.Frame.
func TestNoParallelModalChrome(t *testing.T) {
	assertFileRatchet(
		t,
		[]string{"views", "app"},
		scanParallelModalChrome(t),
		parallelModalChromeCeilings,
		"parallelModalChromeCeilings",
		"direct ui.KindOverlay constructions; use ochazuke/widgets/modal.Frame (BuildOverlay / FitHeightOverlay) + modal.Stack",
	)
}

func cyclomaticComplexity(body *ast.BlockStmt) int {
	if body == nil {
		return 1
	}
	c := 1
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			c++
		case *ast.CaseClause:
			if len(x.List) > 0 {
				c++
			}
		case *ast.CommClause:
			if x.Comm != nil {
				c++
			}
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				c++
			}
		}
		return true
	})
	return c
}

func cyclomaticChecks(fset *token.FileSet, path string, f *ast.File, lines []string) []hygieneFinding {
	var out []hygieneFinding
	for _, decl := range f.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		c := cyclomaticComplexity(fd.Body)
		if c <= maxCyclomaticComplexity {
			continue
		}
		fnName := funcDeclName(fd)
		ln := fset.Position(fd.Pos()).Line
		out = append(out, hygieneFinding{
			Rule:     ruleComplexityCyclo,
			Category: categoryCyclomatic,
			File:     path,
			Line:     ln,
			Func:     fnName,
			Detail:   fmt.Sprintf("cyclomatic complexity %d exceeds cap %d", c, maxCyclomaticComplexity),
			Snippet:  lineSnippet(lines, ln),
			Reusable: reusableCyclomatic,
			Value:    c,
			Cap:      maxCyclomaticComplexity,
		})
	}
	return out
}

func scanCyclomaticComplexity(t *testing.T) []hygieneFinding {
	t.Helper()
	fset := token.NewFileSet()
	var all []hygieneFinding
	for _, dir := range []string{"app", "views", "data"} {
		for _, path := range nonTestGoFiles(t, dir) {
			f := parseGoFile(t, fset, path)
			lines := readSourceLines(t, path)
			all = append(all, cyclomaticChecks(fset, path, f, lines)...)
		}
	}
	for i := range all {
		key := all[i].File + ":" + all[i].Func
		if ceiling := cyclomaticCeilings[key]; ceiling > 0 && all[i].Value <= ceiling {
			all[i].Severity = "ratcheted"
		} else {
			all[i].Severity = "blocked"
		}
	}
	return all
}

// TestMaxCyclomaticComplexity enforces a strict McCabe cyclomatic complexity
// cap of <= 12 on every new function in app/, views/, and data/, with a
// two-way shrink-only per-function ratchet for existing functions above 12.
func TestMaxCyclomaticComplexity(t *testing.T) {
	findings := scanCyclomaticComplexity(t)
	seen := map[string]bool{}
	for _, f := range findings {
		key := f.File + ":" + f.Func
		seen[key] = true
		ceiling := cyclomaticCeilings[key]
		switch {
		case ceiling == 0:
			t.Errorf("%s:%d (%s): cyclomatic complexity %d exceeds cap %d; decompose into pure data tables or cohesive helpers", f.File, f.Line, f.Func, f.Value, maxCyclomaticComplexity)
		case f.Value > ceiling:
			t.Errorf("%s:%d (%s): cyclomatic complexity %d exceeds ratchet ceiling %d", f.File, f.Line, f.Func, f.Value, ceiling)
		case f.Value < ceiling:
			t.Errorf("%s:%d (%s): cyclomatic complexity %d is under its ceiling of %d: lower cyclomaticCeilings[%q] to %d", f.File, f.Line, f.Func, f.Value, ceiling, key, f.Value)
		}
	}
	for key, ceiling := range cyclomaticCeilings {
		if ceiling <= maxCyclomaticComplexity {
			t.Errorf("cyclomaticCeilings[%q] = %d is <= cap %d: remove stale entry", key, ceiling, maxCyclomaticComplexity)
			continue
		}
		if !seen[key] {
			t.Errorf("cyclomaticCeilings lists %q (ceiling %d), which is now <= %d or gone: remove its entry", key, ceiling, maxCyclomaticComplexity)
		}
	}
}

func annotateFileSeverity(findings []hygieneFinding, ceilings map[string]int) []hygieneFinding {
	counts := map[string]int{}
	for _, f := range findings {
		counts[f.File]++
	}
	for i := range findings {
		c := ceilings[findings[i].File]
		if c > 0 && counts[findings[i].File] <= c {
			findings[i].Severity = "ratcheted"
		} else {
			findings[i].Severity = "blocked"
		}
	}
	return findings
}

func assertFileRatchet(t *testing.T, dirs []string, findings []hygieneFinding, ceilings map[string]int, mapName, reason string) {
	t.Helper()
	counts := map[string]int{}
	for _, f := range findings {
		counts[f.File]++
	}
	seen := map[string]bool{}
	for _, dir := range dirs {
		for _, path := range nonTestGoFiles(t, dir) {
			seen[path] = true
			count, ceiling := counts[path], ceilings[path]
			switch {
			case count > ceiling:
				t.Errorf("%s: %d %s (ceiling %d)", path, count, reason, ceiling)
			case count < ceiling:
				t.Errorf("%s: %d findings, under its ceiling of %d: lower %s[%q] to %d", path, count, ceiling, mapName, path, count)
			}
		}
	}
	for file, ceiling := range ceilings {
		if !seen[file] {
			t.Errorf("%s lists %s, which is gone: remove its entry", mapName, file)
			continue
		}
		if ceiling <= 0 {
			t.Errorf("%s lists %s with non-positive ceiling %d: remove its entry", mapName, file, ceiling)
		}
	}
}

// --- Constitutional-law guards --------------------------------------------------
//
// The seven tests below enforce the Constitutional Laws at the top of AGENTS.md.
// Their ceilings (hygiene_ceilings_test.go) are locked to the exact present
// count and only shrink.

// hidingPropRe names the struct fields law 1 (Complete Transparency) forbids.
var hidingPropRe = regexp.MustCompile(`^(FormHidden|Hidden|InternalOnly|OmitFrom\w*|HideIn\w*|SkipIn\w*)$`)

// TestNoHidingOrExclusionProps fails on any struct field in data/, views/,
// app/ or internal/ named as a hiding or omission prop. The ceiling is zero.
func TestNoHidingOrExclusionProps(t *testing.T) {
	fset := token.NewFileSet()
	scanned := 0
	walkRepoGoFiles(t, false, func(rel string) {
		if !slices.ContainsFunc([]string{"data/", "views/", "app/", "internal/"}, func(dir string) bool { return strings.HasPrefix(rel, dir) }) {
			return
		}
		scanned++
		ast.Inspect(parseGoFile(t, fset, rel), func(n ast.Node) bool {
			st, ok := n.(*ast.StructType)
			if !ok || st.Fields == nil {
				return true
			}
			for _, field := range st.Fields.List {
				for _, name := range field.Names {
					if hidingPropRe.MatchString(name.Name) {
						t.Errorf("%s: struct field %q is a hiding/omission prop: every field is visible and inspectable (Constitutional Law 1)", fset.Position(name.Pos()), name.Name)
					}
				}
			}
			return true
		})
	})
	if scanned == 0 {
		t.Fatal("no Go files scanned in data/, views/, app/, internal/")
	}
}

// renderedSurface is one registered page or space and its rendered view tree.
type renderedSurface struct {
	id   string // registry id; dynamic ids are normalised by surfaceCeilingKey
	root ui.ViewNode
}

var renderedSurfacesMemo []renderedSurface

// surfaceCeilingKey makes a registry id usable as a ceiling key: a dynamic
// tab id carrying a record id ("project:<id>") becomes "project:*".
func surfaceCeilingKey(id string) string {
	if prefix, _, ok := strings.Cut(id, ":"); ok {
		return prefix + ":*"
	}
	return id
}

// seedEveryNoun creates a few records of every registered noun so each page
// renders its collections with rows, not its empty state.
func seedEveryNoun(t *testing.T, store *data.Store) {
	t.Helper()
	parent, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Guard Project", "workStatus": "active"}}, app.User)
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	schemas := store.Registry().List()
	slices.SortFunc(schemas, func(x, y data.Schema) int { return strings.Compare(x.Kind, y.Kind) })
	for _, sc := range schemas {
		for i := range 4 {
			fields := map[string]any{}
			for _, f := range sc.Fields {
				switch f.Name {
				case "title", "name", "body", "command", "value", "binary":
					fields[f.Name] = fmt.Sprintf("%s %s %d", sc.Kind, f.Name, i)
				case "task", "parent":
					fields[f.Name] = parent.Ref()
				}
			}
			// A noun that needs more than these fields simply stays unseeded.
			_, _, _ = store.Create(data.CreateInput{Kind: sc.Kind, Fields: fields}, app.User)
		}
	}
}

// renderRegisteredSurfaces opens every page and space in the app's own
// registry (the frames of core.State.Pages, built from the space and
// standalone-page registries plus every dynamic tab) and returns each one's
// rendered ViewNode tree. Nothing here lists a page by name. Modals have no
// registry yet, so they are covered only where a page renders one.
func renderRegisteredSurfaces(t *testing.T) []renderedSurface {
	t.Helper()
	if renderedSurfacesMemo != nil {
		return renderedSurfacesMemo
	}
	home := t.TempDir()
	for _, name := range []string{"alpha.md", "beta.md", "gamma.md", "delta.md"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte("# "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	cfgDir := t.TempDir()
	settings := fmt.Sprintf(`{%q: %q, %q: true}`, app.SetSelfHostedFeaturesEnabled, app.SelfHostedFeaturesOn, app.SetProjectsTopNavTab)
	if err := os.WriteFile(filepath.Join(cfgDir, "settings.json"), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	seedEveryNoun(t, store)
	a, err := app.New(store, app.Options{ConfigDir: cfgDir})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer a.Close()
	d := app.NewDriver(a, 170, 50)

	open := func(cmd string, args map[string]any) {
		d.Send(core.CommandEvent{Command: core.Command{ID: cmd, Args: args, Actor: app.User}})
		_ = d.Frame()
	}
	var out []renderedSurface
	done := map[string]bool{}
	openedProjectTab := false
	for {
		var pending []string
		for id := range a.State().Pages {
			if !done[id] {
				pending = append(pending, id)
			}
		}
		if len(pending) == 0 && !openedProjectTab {
			// Dynamic tabs register a page when opened: open the seeded
			// project's tab from the Projects directory, then keep going.
			// Template pages (the Dynamic Noun Index) register a page per
			// route opened: open a built-in noun's index, an archived index
			// and a meta-noun's index.
			openedProjectTab = true
			open(core.CmdPageOpen, map[string]any{"id": app.SpaceProjects})
			open(app.CmdProjectTabOpen, nil)
			for _, route := range []string{"index:task", "archived:lane", "index:route"} {
				open(core.CmdPageOpen, map[string]any{"id": route})
			}
			continue
		}
		if len(pending) == 0 {
			break
		}
		sort.Strings(pending)
		for _, id := range pending {
			done[id] = true
			open(core.CmdPageOpen, map[string]any{"id": id})
			if a.Space() != id {
				t.Errorf("registered page %q did not open (active page %q, status %q): the guard cannot see it", id, a.Space(), a.Status())
				continue
			}
			out = append(out, renderedSurface{id: id, root: a.View(a.State())})
		}
	}
	if len(out) < 8 || !slices.ContainsFunc(out, func(sf renderedSurface) bool { return strings.HasPrefix(sf.id, app.ProjectTabPrefix) }) {
		t.Fatalf("only %d registered surfaces rendered, or no project tab among them; the page registry discovery is broken", len(out))
	}
	renderedSurfacesMemo = out
	return out
}

// walkViewNodes calls fn for n and every descendant.
func walkViewNodes(n ui.ViewNode, fn func(ui.ViewNode)) {
	fn(n)
	for _, ch := range n.Children {
		walkViewNodes(ch, fn)
	}
}

// assertSurfaceRatchet compares per-surface offender ids with shrink-only
// ceilings: more than the ceiling fails, and so does fewer (lower the ceiling).
// An offender seen on several surfaces (shared chrome) counts once, on the
// first surface in id order.
func assertSurfaceRatchet(t *testing.T, offenders map[string][]string, ceilings map[string]int, mapName, reason string) {
	t.Helper()
	keys := make([]string, 0, len(offenders))
	for k := range offenders {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		ids := offenders[key]
		switch ceiling := ceilings[key]; {
		case len(ids) > ceiling:
			t.Errorf("%s: %d %s (ceiling %d): %s", key, len(ids), reason, ceiling, strings.Join(ids, ", "))
		case len(ids) < ceiling:
			t.Errorf("%s: %d findings, under its ceiling of %d: lower %s[%q] to %d", key, len(ids), ceiling, mapName, key, len(ids))
		}
	}
	for key, ceiling := range ceilings {
		if _, ok := offenders[key]; !ok {
			t.Errorf("%s lists %s, which no longer renders: remove its entry", mapName, key)
		} else if ceiling <= 0 {
			t.Errorf("%s lists %s with non-positive ceiling %d: remove its entry", mapName, key, ceiling)
		}
	}
}

// surfaceOffenders walks every registered surface and collects, per surface
// ceiling key, the ids of nodes that offend. Every surface gets a key, so a
// clean surface is recorded as zero.
func surfaceOffenders(t *testing.T, offends func(ui.ViewNode) bool) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	seen := map[string]bool{}
	for _, sf := range renderRegisteredSurfaces(t) {
		key := surfaceCeilingKey(sf.id)
		if _, ok := out[key]; !ok {
			out[key] = nil
		}
		walkViewNodes(sf.root, func(n ui.ViewNode) {
			if !offends(n) {
				return
			}
			id := n.ID
			if id == "" {
				id = "(no id " + string(n.Kind) + ")"
			}
			if dedupe := surfaceCeilingKey(id); !seen[dedupe] {
				seen[dedupe] = true
				out[key] = append(out[key], id)
			}
		})
	}
	return out
}

// isHandRolledList reports a stack or scroll holding more than two focusable
// text rows: a list or tree built by hand instead of from a widget.
func isHandRolledList(n ui.ViewNode) bool {
	if n.Kind != ui.KindVStack && n.Kind != ui.KindScroll {
		return false
	}
	rows := 0
	for _, ch := range n.Children {
		if ch.Kind == ui.KindText && ch.Focusable {
			rows++
		}
	}
	return rows > 2
}

// TestNoHandRolledListsOrTrees walks the rendered view of every registered
// page and space and fails on any hand-rolled list (law 3: one system, no
// special cases). The Features page must be clean.
func TestNoHandRolledListsOrTrees(t *testing.T) {
	row := ui.ViewNode{Kind: ui.KindText, Focusable: true}
	if !isHandRolledList(ui.ViewNode{Kind: ui.KindScroll, Children: []ui.ViewNode{row, row, row}}) ||
		isHandRolledList(ui.ViewNode{Kind: ui.KindVStack, Children: []ui.ViewNode{row, row}}) {
		t.Fatal("isHandRolledList no longer detects three focusable text rows in a stack or scroll")
	}
	offenders := surfaceOffenders(t, isHandRolledList)
	if ids, ok := offenders[app.SpaceFeatures]; !ok || len(ids) != 0 {
		t.Errorf("Features page must render with zero hand-rolled lists (rendered=%v): %v", ok, ids)
	}
	assertSurfaceRatchet(t, offenders, handRolledListCeilings, "handRolledListCeilings", "hand-rolled list(s) of focusable text rows; use the tree, table or list widget")
}

// isCollectionWithoutFilterTrait reports a list, tree or table that does not
// filter: no FilterSpec and no filter trait among its effective traits
// (declared, else its kind's defaults in ochazuke's kind_traits.json).
func isCollectionWithoutFilterTrait(n ui.ViewNode) bool {
	if n.Kind != "list" && n.Kind != ui.KindTree && n.Kind != ui.KindTable {
		return false
	}
	return n.Filter == nil && !slices.Contains(n.EffectiveTraits(), traits.TraitFilter)
}

// TestUniversalTraitCompliance walks the rendered view of every registered
// page and space and fails on any list, tree or table that does not declare
// the filter trait. The Features page must be fully compliant and must render
// its nav as a tree.
func TestUniversalTraitCompliance(t *testing.T) {
	offenders := surfaceOffenders(t, isCollectionWithoutFilterTrait)
	if ids, ok := offenders[app.SpaceFeatures]; !ok || len(ids) != 0 {
		t.Errorf("Features page must have zero collections without the filter trait (rendered=%v): %v", ok, ids)
	}
	navIsTree := false
	for _, sf := range renderRegisteredSurfaces(t) {
		if sf.id != app.SpaceFeatures {
			continue
		}
		if nav := sf.root.Find("features.nav.tree"); nav != nil && nav.Kind == ui.KindTree && slices.Contains(nav.Traits, traits.TraitFilter) {
			navIsTree = true
		}
	}
	if !navIsTree {
		t.Error("features.nav must render as a KindTree declaring the filter trait")
	}
	assertSurfaceRatchet(t, offenders, traitComplianceCeilings, "traitComplianceCeilings", "list/tree/table node(s) without the filter trait")
}

// Code-defined instance categories counted by TestNoCodeDefinedInstances.
const (
	instSchemaLiteral  = "data.Schema literals"
	instSpaceEntry     = "spaceDef registry entries"
	instStandalonePage = "standalonePages entries"
	instViewsPageSpec  = "views *PageSpec structs"
	instBindingRow     = "Go binding rows"
	instModeLiteral    = "Go core.Mode literals"
	instSettingSpec    = "Go setting specs"
	instCommandSpec    = "Go command specs"
)

// writesSourceText reports whether an expression holds a literal written in
// the Go source (a string or number). A binding row built only from values
// read at run time (another row, a catalog entry, a computed free key) is
// not an instance; a row whose keys, command or hint are spelled in Go is.
func writesSourceText(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if _, ok := n.(*ast.BasicLit); ok {
			found = true
		}
		return !found
	})
	return found
}

func isIdentNamed(expr ast.Expr, name string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == name
}

// specLiterals finds non-empty spec literals, including elided elements in
// typed slices and maps. Empty values are used for failed lookups.
func specLiterals(lit *ast.CompositeLit, name string) []*ast.CompositeLit {
	matches := func(expr ast.Expr) bool {
		if sel, ok := expr.(*ast.SelectorExpr); ok {
			return sel.Sel.Name == name
		}
		return isIdentNamed(expr, name)
	}
	if len(lit.Elts) > 0 && matches(lit.Type) {
		return []*ast.CompositeLit{lit}
	}
	switch typ := lit.Type.(type) {
	case *ast.ArrayType:
		if !matches(typ.Elt) {
			return nil
		}
	case *ast.MapType:
		if !matches(typ.Value) {
			return nil
		}
	default:
		return nil
	}
	var found []*ast.CompositeLit
	for _, expr := range lit.Elts {
		if kv, ok := expr.(*ast.KeyValueExpr); ok {
			expr = kv.Value
		}
		if el, ok := expr.(*ast.CompositeLit); ok && el.Type == nil && len(el.Elts) > 0 {
			found = append(found, el)
		}
	}
	return found
}

// Setting metadata uses core.ParamSpec in the Settings form. Other forms and
// verb arguments use the same type for parameters, so count it in setting
// declarations and otherwise only when a Name refers to a setting key.
func isSettingParam(lit *ast.CompositeLit) bool {
	for _, field := range lit.Elts {
		kv, ok := field.(*ast.KeyValueExpr)
		if !ok || !isIdentNamed(kv.Key, "Name") {
			continue
		}
		name := kv.Value
		if sel, ok := name.(*ast.SelectorExpr); ok {
			name = sel.Sel
		}
		if id, ok := name.(*ast.Ident); ok && strings.HasPrefix(id.Name, "Set") {
			return true
		}
	}
	return false
}

// codeDefinedInstanceCounts counts, by category, the instances still defined
// in Go: noun schemas, registered spaces and standalone pages, per-page view
// specs, binding rows with source-written text, modes, setting specs and command specs.
func codeDefinedInstanceCounts(t *testing.T) map[string]int {
	t.Helper()
	counts := map[string]int{
		instSchemaLiteral: 0, instSpaceEntry: 0, instStandalonePage: 0, instViewsPageSpec: 0,
		instBindingRow: 0, instModeLiteral: 0, instSettingSpec: 0, instCommandSpec: 0,
	}
	fset := token.NewFileSet()
	walkRepoGoFiles(t, false, func(rel string) {
		if strings.HasPrefix(rel, "examples/") {
			return
		}
		inData, inApp, inViews := strings.HasPrefix(rel, "data/"), strings.HasPrefix(rel, "app/"), strings.HasPrefix(rel, "views/")
		var settingDeclEnd token.Pos
		ast.Inspect(parseGoFile(t, fset, rel), func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				if strings.Contains(strings.ToLower(x.Name.Name), "setting") {
					settingDeclEnd = x.End()
				}
			case *ast.CompositeLit:
				if inApp {
					counts[instCommandSpec] += len(specLiterals(x, "CommandSpec"))
					counts[instSettingSpec] += len(specLiterals(x, "SettingSpec"))
					for _, p := range specLiterals(x, "ParamSpec") {
						if p.Pos() < settingDeclEnd || isSettingParam(p) {
							counts[instSettingSpec]++
						}
					}
				}
				switch typ := x.Type.(type) {
				case *ast.SelectorExpr:
					if len(x.Elts) > 0 && isIdentNamed(typ.X, "data") && typ.Sel.Name == "Schema" {
						counts[instSchemaLiteral]++
					}
					if len(x.Elts) > 0 && inApp && isIdentNamed(typ.X, "core") && typ.Sel.Name == "Binding" && writesSourceText(x) {
						counts[instBindingRow]++
					}
					if len(x.Elts) > 0 && isIdentNamed(typ.X, "core") && typ.Sel.Name == "Mode" {
						counts[instModeLiteral]++
					}
				case *ast.Ident:
					if len(x.Elts) > 0 && inData && typ.Name == "Schema" {
						counts[instSchemaLiteral]++
					}
					if inApp && typ.Name == "spaceDef" {
						counts[instSpaceEntry]++
					}
					if inApp && typ.Name == "standalonePageDef" {
						counts[instStandalonePage]++
					}
				case *ast.ArrayType:
					if sel, ok := typ.Elt.(*ast.SelectorExpr); ok && isIdentNamed(sel.X, "core") && sel.Sel.Name == "Mode" {
						counts[instModeLiteral] += len(x.Elts)
					}
					if inApp && isIdentNamed(typ.Elt, "spaceDef") {
						counts[instSpaceEntry] += len(x.Elts)
					}
					if inData && isIdentNamed(typ.Elt, "Schema") {
						for _, el := range x.Elts {
							if lit, ok := el.(*ast.CompositeLit); ok && lit.Type == nil {
								counts[instSchemaLiteral]++
							}
						}
					}
				case *ast.MapType:
					if inApp && isIdentNamed(typ.Value, "standalonePageDef") {
						counts[instStandalonePage] += len(x.Elts)
					}
				}
			case *ast.CallExpr:
				if inApp && isIdentNamed(x.Fun, "bind") {
					counts[instBindingRow]++
				}
			case *ast.TypeSpec:
				if _, isStruct := x.Type.(*ast.StructType); isStruct && inViews && strings.HasSuffix(x.Name.Name, "PageSpec") {
					counts[instViewsPageSpec]++
				}
			}
			return true
		})
	})
	return counts
}

// TestNoCodeDefinedInstances locks the number of instances defined in Go
// (law 3: instances are data, code is only the system). A new one fails; a
// removed one asks for the ceiling to be lowered.
func TestNoCodeDefinedInstances(t *testing.T) {
	counts := codeDefinedInstanceCounts(t)
	for category, count := range counts {
		switch ceiling, ok := codeDefinedInstanceCeilings[category]; {
		case !ok:
			t.Errorf("codeDefinedInstanceCeilings has no entry for %q (count %d)", category, count)
		case count > ceiling:
			t.Errorf("%s: %d defined in Go (ceiling %d): define the new instance in a config/data file, not in code", category, count, ceiling)
		case count < ceiling:
			t.Errorf("%s: %d defined in Go, under its ceiling of %d: lower codeDefinedInstanceCeilings[%q] to %d", category, count, ceiling, category, count)
		}
	}
	for category := range codeDefinedInstanceCeilings {
		if _, ok := counts[category]; !ok {
			t.Errorf("codeDefinedInstanceCeilings lists unknown category %q: remove its entry", category)
		}
	}
}

// actionHandlerFindings returns one finding per Go command handler
// registration (x.handle(...)) in app/.
func actionHandlerFindings(t *testing.T) []hygieneFinding {
	t.Helper()
	fset := token.NewFileSet()
	var findings []hygieneFinding
	for _, path := range nonTestGoFiles(t, "app") {
		ast.Inspect(parseGoFile(t, fset, path), func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "handle" {
				findings = append(findings, hygieneFinding{File: path, Line: fset.Position(call.Pos()).Line})
			}
			return true
		})
	}
	return findings
}

// TestActionCatalogBoundary locks the number of bespoke Go command handlers
// per app/ file (law 3: new behaviour composes catalog verbs in data). A new
// handler fails; a removed one asks for the ceiling to be lowered.
func TestActionCatalogBoundary(t *testing.T) {
	assertFileRatchet(t, []string{"app"}, actionHandlerFindings(t), actionHandlerCeilings,
		"actionHandlerCeilings", "Go command handler registration(s); compose existing catalog verbs in bindings/actions data instead")
}

// categoryGuardRe matches a binding guard that tests which category a
// property is in. There is one category: Property.
var categoryGuardRe = regexp.MustCompile(`!\s*facts\.(column|readOnly|immutable|system|builtin|internal)\b`)

// categoryIdents are the names of the old parallel lists and tests of
// "record column" against "field"; storage is private to data/.
var categoryIdents = []string{"IsUniversalField", "TwoStateColumns", "TwoStateColumn", "RecordColumns", "RecordColumn", "ColumnToggleState"}

// whenGuards collects every "when" string of a decoded binding file.
func whenGuards(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if s, ok := val.(string); ok && k == "when" {
				*out = append(*out, s)
			}
			whenGuards(val, out)
		}
	case []any:
		for _, val := range x {
			whenGuards(val, out)
		}
	}
}

// TestNoCategoryExclusionGuards: no binding guard and no code above data/
// tells a "column" from a "field", or a read-only, immutable, system,
// built-in or internal property from an editable one. Every property is
// edited by the same keys through the same pipeline (Constitutional Law 4).
// Ceiling: zero.
func TestNoCategoryExclusionGuards(t *testing.T) {
	files, err := filepath.Glob("app/bindings/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no binding files: %v", err)
	}
	guards := 0
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		var whens []string
		whenGuards(doc, &whens)
		guards += len(whens)
		for _, w := range whens {
			if m := categoryGuardRe.FindString(w); m != "" {
				t.Errorf("%s: guard %q tests a property category (%s): every property is editable through one pipeline (Constitutional Law 4)", path, w, m)
			}
		}
	}
	if guards == 0 {
		t.Fatal("no when guards scanned in app/bindings")
	}

	fset := token.NewFileSet()
	scanned := 0
	walkRepoGoFiles(t, true, func(rel string) {
		if !strings.HasPrefix(rel, "views/") && !strings.HasPrefix(rel, "app/") {
			return
		}
		scanned++
		ast.Inspect(parseGoFile(t, fset, rel), func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Ident:
				if slices.Contains(categoryIdents, x.Name) {
					t.Errorf("%s: %s is a parallel property category: read data.UniversalFields / Schema.AllFields (Constitutional Law 4)", fset.Position(x.Pos()), x.Name)
				}
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && id.Name == "row" && x.Sel.Name == "Column" {
					t.Errorf("%s: row.Column reads where a property is stored; that is private to data/ (Constitutional Law 4)", fset.Position(x.Pos()))
				}
			case *ast.IndexExpr:
				if isFactsExpr(x.X) && isStringLit(x.Index, "column") {
					t.Errorf("%s: Facts[\"column\"] tells a column from a field; there is one category (Constitutional Law 4)", fset.Position(x.Pos()))
				}
			case *ast.KeyValueExpr:
				if isStringLit(x.Key, "column") {
					if _, isMap := x.Value.(*ast.BasicLit); !isMap {
						t.Errorf("%s: a \"column\" fact tells a column from a field; there is one category (Constitutional Law 4)", fset.Position(x.Pos()))
					}
				}
			}
			return true
		})
	})
	if scanned == 0 {
		t.Fatal("no Go files scanned in views/, app/")
	}
}

func isFactsExpr(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return strings.EqualFold(x.Name, "facts")
	case *ast.SelectorExpr:
		return x.Sel.Name == "Facts"
	}
	return false
}

func isStringLit(e ast.Expr, want string) bool {
	lit, ok := e.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING && lit.Value == strconv.Quote(want)
}

// parityValue is a value different from cur for a property of spec, chosen
// from the spec alone: another enum value, a time, a number, a text.
func parityValue(spec data.FieldSpec, cur any) any {
	switch {
	case len(spec.Enum) > 0:
		for _, v := range spec.Enum {
			if v != data.Text(cur) {
				return v
			}
		}
	case spec.ShowFormat == data.ShowFormatTime:
		return "2031-02-03T04:05:06Z"
	case spec.Type == core.ParamInt:
		return int64(4242)
	}
	return "parity-" + spec.Name
}

// TestUniversalPropertyParity: every property of data/universal_fields.json
// is a field of the Edit form and takes a real edit through the store; is a
// focusable field row of the Show page in every show.layout, where enter
// edits or toggles it with no guard in the way; and a two-state one is the
// same toggle badge on and off (Constitutional Law 4).
func TestUniversalPropertyParity(t *testing.T) {
	names := data.UniversalFieldNames()
	if len(names) == 0 {
		t.Fatal("data/universal_fields.json lists no property")
	}
	for _, layout := range []string{"classic", "ledger", "stacked"} {
		t.Run(layout, func(t *testing.T) {
			cfgDir := t.TempDir()
			settings := fmt.Sprintf(`{%q: %q, %q: %q, %q: %q}`, app.SetShowLayout, layout, app.SetIndexPaneLayout, layout, app.SetShowEmptyMode, app.ShowEmptyShow)
			if err := os.WriteFile(filepath.Join(cfgDir, "settings.json"), []byte(settings), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", t.TempDir())
			store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			a, err := app.New(store, app.Options{ConfigDir: cfgDir})
			if err != nil {
				t.Fatalf("app.New: %v", err)
			}
			defer a.Close()
			d := app.NewDriver(a, 170, 60)
			specs := map[string]data.FieldSpec{}
			for _, f := range store.Registry().UniversalFields() {
				specs[f.Name] = f
			}
			for _, name := range names {
				spec := specs[name]
				rec, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "parity " + name}}, app.User)
				if err != nil {
					t.Fatal(err)
				}
				ref := rec.Ref()
				value := func(ref core.Ref) any {
					cur, err := store.Get(ref)
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					st, _ := store.WorkspaceStatusValues(ref)
					return data.UniversalValues(*cur, st)[name]
				}

				edit := func(surface string) string {
					d.Send(core.CommandEvent{Command: core.Command{ID: "record.edit", Actor: app.User, Target: &ref,
						Args: map[string]any{"field": name, "surface": surface}}})
					return d.Frame()
				}
				closeModals := func() {
					for range 4 {
						if a.Modal() == "" {
							return
						}
						d.Keys("esc")
					}
				}

				// Edit form: the property is a field of it, focused when asked for.
				if frame := edit(app.EditSurfaceForm); a.Modal() != "form" || !strings.Contains(frame, name) {
					t.Errorf("%s: not a field of the Edit form (modal %q)", name, a.Modal())
				}
				closeModals()

				// Show: a focusable field row that enter acts on.
				_ = edit(app.EditSurfacePage)
				root := a.View(a.State())
				row := root.Find(a.Focus())
				if row == nil || row.Scope != "show.field" || row.Facts["field"] != name || !row.Focusable {
					t.Errorf("%s: no focusable Show field row in layout %s (focus %q, node %+v)", name, layout, a.Focus(), row)
					closeModals()
					continue
				}
				before, mode, modal := value(ref), a.Mode(), a.Modal()
				toggles := spec.Type == core.ParamBool || (spec.Style != nil && spec.Style.Display == data.FieldDisplayBadge && spec.Style.On != "")
				if toggles != (row.Facts["toggle"] == true) {
					t.Errorf("%s: two-state property is not a toggle badge row: facts %v", name, row.Facts)
				}
				d.Keys("enter")
				switch {
				case toggles:
					after := value(ref)
					on := after == true || (spec.Style != nil && data.Text(after) == spec.Style.On)
					if after == before {
						t.Errorf("%s: enter did not toggle it (still %v)", name, before)
					} else if root = a.View(a.State()); true {
						if n := root.Find(a.Focus()); n == nil || n.Facts["toggle"] != true || n.Facts["on"] != on {
							t.Errorf("%s: toggled row is not the badge of %v: %+v", name, after, n)
						}
					}
				case a.Mode() == mode && a.Modal() == modal:
					t.Errorf("%s: enter on the Show row opened no editor (mode %s, status %q)", name, a.Mode(), a.Status())
				}
				closeModals()

				// Store: a real edit round-trips through the one write boundary.
				want := parityValue(spec, value(ref))
				moved, _, err := store.ApplyProps(ref, map[string]any{name: want}, app.User)
				if err != nil {
					t.Errorf("%s: ApplyProps(%v): %v", name, want, err)
					continue
				}
				got := value(moved.Ref())
				if a, errA := data.ParseTime(data.Text(got)); errA == nil {
					if b, errB := data.ParseTime(data.Text(want)); errB == nil && a.Equal(b) {
						continue
					}
				}
				if data.Text(got) != data.Text(want) {
					t.Errorf("%s: edit to %v did not round-trip: %v", name, want, got)
				}
			}
		})
	}
}
