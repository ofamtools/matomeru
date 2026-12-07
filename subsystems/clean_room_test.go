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

// entryPoints names each subsystem package's entry-point struct: the package
// is the namespace, and <name>.New(...) returns its one entry point.
var entryPoints = map[string]string{
	"records": "Records", "catalog": "Catalog", "actions": "Actions",
	"ui": "UI", "rendering": "Rendering", "registry": "Registry",
	"config":   "Config",
	"terminal": "Terminal", "messaging": "Messaging", "filesystem": "Filesystem",
	"serving": "Serving", "aitools": "AITools",
	"caching": "Caching", "scheduling": "Scheduling", "capabilities": "Capabilities",
	"notifications": "Notifications", "navigation": "Navigation", "events": "Events",
	"search": "Search", "decks": "Decks", "checklists": "Checklists",
	"refiner": "Refiner", "queue": "Queue", "reminders": "Reminders",
}

// sharedPackages are the directories under subsystems/ that are not
// subsystems: the value objects every subsystem shares.
var sharedPackages = map[string]bool{"values": true, "viewtree": true}

// bannedName is the wrapper-layer word no file or exported type may carry.
var bannedName = "Fac" + "ade"

// subsystemDirs lists every subsystem directory under subsystems/.
func subsystemDirs(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read subsystems/: %v", err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !sharedPackages[e.Name()] {
			dirs = append(dirs, e.Name())
		}
	}
	return dirs
}

// packageFiles parses every non-test Go file of subsystems/<name>/.
func packageFiles(t *testing.T, name string) map[string]*ast.File {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(name, "*.go"))
	if err != nil {
		t.Fatalf("glob %s: %v", name, err)
	}
	files := map[string]*ast.File{}
	fset := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		files[path] = file
	}
	return files
}

// TestSubsystemLayout enforces package-as-namespace: every subsystem
// directory has subsystems/<name>/<name>.go declaring its entry-point struct
// and New, no outer subsystems/<name>.go wraps it a second time, and no file
// or exported type under subsystems/ is named after the old wrapper layer.
func TestSubsystemLayout(t *testing.T) {
	dirs := subsystemDirs(t)
	if len(dirs) != len(entryPoints) {
		t.Errorf("subsystem directories %v do not match entryPoints (update entryPoints)", dirs)
	}
	for _, name := range dirs {
		want, ok := entryPoints[name]
		if !ok {
			t.Errorf("subsystems/%s has no entry point named in entryPoints", name)
			continue
		}
		if _, err := os.Stat(name + ".go"); err == nil {
			t.Errorf("forbidden subsystems/%s.go exists (the package subsystems/%s is the entry point)", name, name)
		}
		entry := filepath.Join(name, name+".go")
		file, err := parser.ParseFile(token.NewFileSet(), entry, nil, 0)
		if err != nil {
			t.Errorf("missing entry-point file subsystems/%s: %v", entry, err)
			continue
		}
		hasStruct, hasNew := false, false
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "New" {
				hasNew = true
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if _, _, ok := aggregateStruct(n, map[string]bool{want: true}); ok {
				hasStruct = true
			}
			return true
		})
		if !hasStruct {
			t.Errorf("subsystems/%s declares no %s struct", entry, want)
		}
		if !hasNew {
			t.Errorf("subsystems/%s declares no New constructor", entry)
		}
	}
	checkNoBannedNames(t)
}

// checkNoBannedNames fails on any file name or exported type name under
// subsystems/ that contains bannedName, in any letter case.
func checkNoBannedNames(t *testing.T) {
	t.Helper()
	banned := strings.ToLower(bannedName)
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.Contains(strings.ToLower(d.Name()), banned) {
			t.Errorf("subsystems/%s is named after the %s layer", path, bannedName)
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if spec, ok := n.(*ast.TypeSpec); ok && spec.Name.IsExported() && strings.Contains(strings.ToLower(spec.Name.Name), banned) {
				t.Errorf("subsystems/%s: exported type %s is named after the %s layer", path, spec.Name.Name, bannedName)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk subsystems/: %v", err)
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

// TestEntryPointPurity enforces that New and every exported method on the
// entry-point structs is thin delegation (at most 3 statements; zero
// business logic).
func TestEntryPointPurity(t *testing.T) {
	for name, entry := range entryPoints {
		for path, file := range packageFiles(t, name) {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil || !entryPointFunc(fn, entry) {
					continue
				}
				if len(fn.Body.List) > 3 {
					t.Errorf("subsystems/%s %s has %d statements (entry-point methods must delegate in <= 3 statements)", path, fn.Name.Name, len(fn.Body.List))
				}
			}
		}
	}
}

// entryPointFunc reports whether fn is the package's New constructor or an
// exported method on its entry-point struct.
func entryPointFunc(fn *ast.FuncDecl, entry string) bool {
	if fn.Recv == nil {
		return fn.Name.Name == "New"
	}
	return fn.Name.IsExported() && strings.TrimPrefix(exprName(fn.Recv.List[0].Type), "*") == entry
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

// statefulAggregates names every stateful aggregate, result object, subsystem
// entry point and engine type: each must keep ALL of its fields unexported so it is the only
// thing managing its own data and others reach it only through methods.
var statefulAggregates = []string{
	"Record", "RecordSet", "SaveResult", "Catalog", "NounProfile",
	"Evaluation", "ActionRun", "ResponderChain", "Chord", "RunState",
	"Nav", "Layout", "HintManager", "TextInput", "Region", "Page",
	"Layer", "TabBar", "JumpList", "Screen", "Frame", "ViewTree",
	"Records", "Actions", "UI", "Rendering", "Registry", "Config",
	"engine", "Loader", "Projector",
	"PagedSet", "Named",
	"Pagination", "DataPage",
	"QueryResult", "Scope", "LineageItem",
	"union", "Change",
	"Terminal", "Messaging", "Filesystem",
	"Serving", "Prototype", "AITools", "FileHandler",
	"ScreenBuffer", "TerminalBuffer", "TerminalFrameEvent", "TerminalSpawnEvent", "Session", "daemonClient", "draft", "peerReader",
	"Caching", "Scheduling", "DebounceGate", "Capabilities", "Notifications", "ToastQueue",
	"Navigation", "Axis", "SpatialGrid", "LayerStack", "JumpHistory",
	"Events", "subscription", "Search", "QueryPlan", "FuzzyMatcher",
	"Decks", "Deck", "DeckEntry", "DeckGroup", "DeckView", "SubmissionBatch", "Submission",
	"cacheLoad", "entry", "deadline",
	"PreviewBridge", "PreviewCache", "PreviewSlot", "TurnCoordinator", "ResourceTable",
	"StatusCache", "PageAssembler", "RegionProjector", "NodeBuilder",
	"StepRunner", "RefResolver", "BindingTable", "DispatchLevels", "GuardExpr",
	"LiveBucket", "InstanceMerger", "KindTable", "KindFileStore", "HTMLDocument",
	"Checklists", "Checklist", "ChecklistItem", "ChecklistFilter", "ChecklistGroup", "ProgressView",
	"Refiner", "RefinementView", "Proposal", "Selection", "SelectedNode",
	"atomicWriter", "treeWalk", "rewritePlan",
	"Queue", "WorkQueue", "Item", "QueueView", "Reminders", "Reminder", "ReminderView",
}

// TestEnginesSealed pins every subsystem package by path: no package exports
// an Engine type, each internal engine and each entry-point struct keeps all
// of its fields unexported, and every subsystem but ui (whose entry point
// holds its loader and projector) has an internal engine. External callers
// can only go through the package's entry point.
func TestEnginesSealed(t *testing.T) {
	for name, entry := range entryPoints {
		seen := map[string]bool{}
		for path, file := range packageFiles(t, name) {
			ast.Inspect(file, func(n ast.Node) bool {
				if spec, ok := n.(*ast.TypeSpec); ok && spec.Name.Name == "Engine" {
					t.Errorf("subsystems/%s exports Engine (the engine is internal; callers use %s.%s)", path, name, entry)
				}
				if found, st, ok := aggregateStruct(n, map[string]bool{"engine": true, entry: true}); ok {
					seen[found] = true
					checkSealed(t, path, found, st)
				}
				return true
			})
		}
		if !seen[entry] {
			t.Errorf("subsystems/%s declares no %s struct", name, entry)
		}
		if name != "ui" && !seen["engine"] {
			t.Errorf("subsystems/%s declares no internal engine struct", name)
		}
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

// TestLoopUsesEntryPointAPIOnly enforces that the prototype wiring (loop.go,
// nouns.go, preview.go) talks to the six subsystems only through exported
// methods: no unexported selector on an entry point, and no reach into an
// engine, loader or projector.
func TestLoopUsesEntryPointAPIOnly(t *testing.T) {
	private := map[string]bool{"engine": true, "loader": true, "projector": true}
	fields := map[string]bool{}
	for _, entry := range entryPoints {
		fields[entry] = true
	}
	fset := token.NewFileSet()
	for _, path := range []string{"loop.go", "nouns.go", "preview.go"} {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			line := fset.Position(sel.Pos()).Line
			if private[sel.Sel.Name] {
				t.Errorf("subsystems/%s:%d reaches into .%s (use the entry point's public API)", path, line, sel.Sel.Name)
			}
			if owner, ok := sel.X.(*ast.SelectorExpr); ok && fields[owner.Sel.Name] && !sel.Sel.IsExported() {
				t.Errorf("subsystems/%s:%d uses unexported %s.%s", path, line, owner.Sel.Name, sel.Sel.Name)
			}
			return true
		})
	}
}
