package matomeru_deps_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const (
	mod      = "ofam.dev/matomeru"
	ochazuke = "ofam.dev/ochazuke"
	oden     = "ofam.dev/oden"
	sqlite   = "modernc.org/sqlite"
	// bubbletea is allowed only in app and cmd/mtm.
	bubbletea = "charm.land/bubbletea/v2"
	// examples/... are programs for readers: they may import anything.
	examples = mod + "/examples/"
	// The PTY and the VT emulator are allowed only in ptyhost.
	pty = "github.com/creack/pty"
	vt  = "tuios.dev/vt"
)

type pkgError struct {
	Err string `json:"Err"`
}

type pkgInfo struct {
	ImportPath   string     `json:"ImportPath"`
	Standard     bool       `json:"Standard"`
	Imports      []string   `json:"Imports"`
	TestImports  []string   `json:"TestImports"`
	XTestImports []string   `json:"XTestImports"`
	Deps         []string   `json:"Deps"`
	Incomplete   bool       `json:"Incomplete"`
	Error        *pkgError  `json:"Error"`
	DepsErrors   []pkgError `json:"DepsErrors"`
}

func runGoList(t *testing.T, args ...string) []pkgInfo {
	t.Helper()
	cmd := exec.Command("go", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go %s failed: %v\nstderr: %s", strings.Join(args, " "), err, stderr.String())
	}
	var pkgs []pkgInfo
	dec := json.NewDecoder(&stdout)
	for {
		var p pkgInfo
		err := dec.Decode(&p)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("decode go %s output: %v", strings.Join(args, " "), err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

// policy states what a package may import outside the standard library.
type policy struct {
	// allow lists the exact non-stdlib import paths the package and its
	// tests may import directly.
	allow []string
	// forbidDeps lists substrings no transitive dependency may contain.
	forbidDeps []string
}

// Bubble Tea, and the Ochazuke adapter that owns it, stay out of every
// foundation package, direct or transitive.
var noTea = []string{"bubbletea", ochazuke + "/tea"}

// noUI keeps a package free of every UI layer, not only Bubble Tea.
var noUI = append([]string{"lipgloss", ochazuke + "/ui", ochazuke + "/widgets", ochazuke + "/buffer"}, noTea...)

// Horizontal peers share only values and the standard library.
var horizontalPeerPolicy = policy{
	allow:      []string{mod + "/subsystems/values"},
	forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
}

var policies = map[string]policy{
	// The module root holds only tests: this one and the hygiene guards, which
	// drive the app to render every registered page (hygiene_test.go).
	mod: {allow: []string{mod + "/app", mod + "/data", mod + "/internal/config", ochazuke + "/core", ochazuke + "/traits", ochazuke + "/ui", ochazuke + "/ui/themecheck"}},
	// The Data API: no UI of any kind, direct or transitive.
	mod + "/data": {
		allow:      []string{sqlite, mod + "/defaults/settings", ochazuke + "/core", ochazuke + "/query"},
		forbidDeps: noUI,
	},
	// Authored ViewNode decoding is shared by MCP and the pure presenters.
	mod + "/internal/pageview": {
		allow:      []string{mod + "/data", ochazuke + "/ui"},
		forbidDeps: noTea,
	},
	mod + "/defaults/pages": {},
	// Bundled catalogs (the verbs of mtm's own record sources): JSON only.
	mod + "/defaults/catalogs": {},
	// Bundled route definitions: embedded JSON only.
	mod + "/defaults/routes": {},
	// Bundled instance loaders use the core specs without UI dependencies.
	mod + "/defaults":          {allow: []string{ochazuke + "/core"}, forbidDeps: noUI},
	mod + "/defaults/settings": {allow: []string{mod + "/defaults", ochazuke + "/core"}, forbidDeps: noUI},
	mod + "/defaults/verbs":    {allow: []string{mod + "/defaults", ochazuke + "/core"}, forbidDeps: noUI},
	// Routes: the navigation currency (load, record facts, resolve, expand)
	// over the Data API and the expression language. No UI of any kind.
	mod + "/routes": {
		allow:      []string{mod + "/data", mod + "/defaults/routes", mod + "/defaults/verbs", ochazuke + "/core", ochazuke + "/expr"},
		forbidDeps: noUI,
	},
	mod + "/internal/config": {
		allow:      []string{mod + "/data", mod + "/defaults/pages", ochazuke + "/config", ochazuke + "/core", ochazuke + "/ui"},
		forbidDeps: noTea,
	},
	// MCP Open UI: ViewNode data over the store.
	mod + "/mcpui": {
		allow:      []string{mod + "/data", mod + "/internal/pageview", mod + "/triage", mod + "/panesearch", mod + "/internal/config", mod + "/contextitems", mod + "/views", ochazuke + "/core", ochazuke + "/ui", ochazuke + "/traits"},
		forbidDeps: noTea,
	},
	// ViewNode generators.
	mod + "/views": {
		allow: []string{
			mod + "/data", mod + "/internal/pageview", ochazuke + "/core", ochazuke + "/ui", ochazuke + "/layout", ochazuke + "/expr", ochazuke + "/traits",
			ochazuke + "/widgets/table", ochazuke + "/widgets/tree", ochazuke + "/widgets/form", ochazuke + "/widgets/picker", ochazuke + "/widgets/modal",
		},
		forbidDeps: noTea,
	},
	// Runs: the one place commands are executed, as run records in the store.
	// No UI of any kind.
	mod + "/runs": {
		allow:      []string{mod + "/data", ochazuke + "/core"},
		forbidDeps: noUI,
	},
	// Extensions: discovery over the store, execution only through runs. A
	// catalog's views are ViewNode data, so ext reads ui's types; its pages
	// and routes are the page and route schemas (internal/config, routes). It
	// draws nothing and stays free of Bubble Tea.
	mod + "/ext": {
		allow:      []string{mod + "/data", mod + "/runs", mod + "/actions", mod + "/internal/config", mod + "/routes", mod + "/defaults/catalogs", ochazuke + "/core", ochazuke + "/ui"},
		forbidDeps: noTea,
	},
	// File handlers: rules as data and the matching of a target to them.
	// Standard library only.
	mod + "/handlers": {
		forbidDeps: append([]string{mod + "/data", sqlite, ochazuke}, noUI...),
	},
	// Triage: rules over signals, through the Data API and the expression
	// language. No UI of any kind.
	mod + "/triage": {
		allow:      []string{mod + "/data", ochazuke + "/core", ochazuke + "/expr"},
		forbidDeps: noUI,
	},
	// PTY sessions: a PTY, a VT emulator and the cursor type of Ochazuke's
	// buffer. It knows nothing of the store, the views or the shell.
	mod + "/ptyhost": {
		allow:      []string{pty, vt, ochazuke + "/buffer"},
		forbidDeps: append([]string{mod + "/data", sqlite, ochazuke + "/ui", ochazuke + "/widgets"}, noTea...),
	},
	// The v1 importer: SQLite to read v1, the Data API to write v2. No UI.
	mod + "/migrate": {
		allow:      []string{sqlite, mod + "/data", ochazuke + "/core"},
		forbidDeps: noUI,
	},
	// Local self-hosted daemon: Unix-socket PTY persistence, HTTP MCP, interactive Markdown web server, harness launch, and schedule ticker.
	mod + "/daemon": {
		allow:      []string{mod + "/internal/config", mod + "/internal/configsources", mod + "/contextitems", mod + "/data", mod + "/mcpui", mod + "/mdweb", mod + "/panesearch", mod + "/ptyhost", mod + "/harness", ochazuke + "/core"},
		forbidDeps: noTea,
	},
	// Interactive deterministic Markdown HTML server: pure stdlib + embedded assets.
	mod + "/mdweb": {
		forbidDeps: append([]string{mod + "/data", sqlite, ochazuke}, noUI...),
	},
	// Agent hook handler: pure stdlib wire client for the daemon Unix socket.
	mod + "/agenthook": {
		forbidDeps: append([]string{mod + "/data", sqlite, ochazuke}, noUI...),
	},
	// Standalone fast hook binary: stdlib + agenthook only.
	mod + "/cmd/mtm-hook": {
		allow:      []string{mod + "/agenthook"},
		forbidDeps: append([]string{mod + "/data", sqlite, ochazuke}, noUI...),
	},
	// Harness registry and harnesses.json config: stdlib and the shared file writer.
	mod + "/harness": {
		allow:      []string{mod + "/internal/configfile"},
		forbidDeps: append([]string{mod + "/data", sqlite, ochazuke}, noUI...),
	},
	// The one JSON config file writer (atomic write, dated backup): pure stdlib.
	mod + "/internal/configfile": {
		forbidDeps: append([]string{mod + "/data", sqlite, ochazuke}, noUI...),
	},
	// Record writers of served nouns over the user's config files, registered
	// by record source name; shared by the app, the daemon and the CLI.
	mod + "/internal/configsources": {
		allow:      []string{mod + "/data", mod + "/harness", mod + "/internal/config", mod + "/internal/configfile", mod + "/routes", ochazuke + "/core", ochazuke + "/config"},
		forbidDeps: noTea,
	},
	// Any SQLite file's tables, columns, rows and SQL: the driver, no UI.
	mod + "/internal/sqlitedb": {
		allow:      []string{sqlite},
		forbidDeps: noUI,
	},
	// The database nouns: opened SQLite files served as records and written
	// back through a record writer; shared by the app and the CLI.
	mod + "/internal/dbsource": {
		allow:      []string{mod + "/data", mod + "/ext", mod + "/internal/sqlitedb", ochazuke + "/core"},
		forbidDeps: noTea,
	},
	// High-signal context items extractor: pure stdlib.
	mod + "/contextitems": {
		forbidDeps: append([]string{mod + "/data", sqlite, ochazuke}, noUI...),
	},
	// New-machine setup and agent/skills/hooks configurator: pure stdlib.
	mod + "/setup": {
		forbidDeps: append([]string{mod + "/data", sqlite, ochazuke}, noUI...),
	},
	// Pre-update backup zips with a version manifest: pure stdlib.
	mod + "/internal/backup": {
		forbidDeps: append([]string{mod + "/data", sqlite, ochazuke}, noUI...),
	},
	// User-defined actions.json loader and namespace action grouping: core only, no UI.
	mod + "/actions": {
		allow:      []string{ochazuke + "/core"},
		forbidDeps: noUI,
	},
	// Global pane & chat-log search: pure corpus, transcript reader, and matcher; no UI.
	mod + "/panesearch": {
		allow:      []string{mod + "/data", ochazuke + "/core", ochazuke + "/traits"},
		forbidDeps: append([]string{mod + "/app"}, noUI...),
	},
	// The application: the only package that wires the foundation onto the
	// engine and its Bubble Tea shell.
	mod + "/app": {
		allow: []string{
			mod + "/data", mod + "/mcpui", mod + "/views", mod + "/runs", mod + "/ext", mod + "/ptyhost", mod + "/handlers", mod + "/triage",
			mod + "/internal/config", mod + "/routes",
			mod + "/defaults", mod + "/defaults/catalogs", mod + "/defaults/pages", mod + "/defaults/routes", mod + "/defaults/settings", mod + "/defaults/verbs",
			mod + "/daemon", mod + "/harness", mod + "/contextitems", mod + "/actions", mod + "/panesearch", mod + "/internal/configfile", mod + "/internal/configsources", mod + "/internal/dbsource", bubbletea,
			ochazuke + "/core", ochazuke + "/ui", ochazuke + "/layout", ochazuke + "/expr", ochazuke + "/config", ochazuke + "/tea", ochazuke + "/recorder", ochazuke + "/traits", ochazuke + "/query",
			ochazuke + "/widgets/table", ochazuke + "/widgets/tree", ochazuke + "/widgets/form", ochazuke + "/widgets/picker", ochazuke + "/widgets/pathpicker",
			ochazuke + "/widgets/bindings", ochazuke + "/widgets/markdown", ochazuke + "/widgets/input", ochazuke + "/widgets/commandline",
			ochazuke + "/widgets/palette", ochazuke + "/widgets/toast", ochazuke + "/widgets/hints", ochazuke + "/widgets/modal",
			ochazuke + "/ui/themecheck",
		},
	},
	// The binary: oden + ochazuke/cli around app, data, mcpui, mdweb, daemon, agenthook, harness, ptyhost, setup and migrate.
	mod + "/cmd/mtm": {
		allow: []string{mod + "/app", mod + "/data", mod + "/mcpui", mod + "/mdweb", mod + "/migrate", mod + "/daemon", mod + "/agenthook", mod + "/harness", mod + "/ptyhost", mod + "/setup", mod + "/panesearch", mod + "/internal/backup", mod + "/internal/config", mod + "/internal/configsources", mod + "/internal/dbsource", ochazuke + "/core", ochazuke + "/config", ochazuke + "/cli", ochazuke + "/traits", ochazuke + "/ui", oden, bubbletea},
	},
	// --- Clean-Room Subsystems Firewall (NEVER imports app/, views/, or mcpui/) ---
	mod + "/subsystems/values": {
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/viewtree": {
		allow:      []string{mod + "/subsystems/values", ochazuke + "/core", ochazuke + "/ui"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite}, noTea...),
	},
	mod + "/subsystems/records": {
		allow:      []string{mod + "/subsystems/values", mod + "/data", ochazuke + "/core", ochazuke + "/query"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noUI...),
	},
	mod + "/subsystems/catalog": {
		allow:      []string{mod + "/subsystems/values", mod + "/defaults/verbs", mod + "/defaults/routes", mod + "/routes", ochazuke + "/core"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noUI...),
	},
	mod + "/subsystems/actions": {
		allow:      []string{mod + "/subsystems/values", ochazuke + "/trie"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite}, noUI...),
	},
	mod + "/subsystems/ui": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/viewtree", mod + "/defaults/pages", mod + "/internal/config", ochazuke + "/core", ochazuke + "/layout", ochazuke + "/ui"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/subsystems/rendering"}, noTea...),
	},
	mod + "/subsystems/rendering": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/viewtree", ochazuke + "/layout", ochazuke + "/ui"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/subsystems/ui", mod + "/data", sqlite}, noTea...),
	},
	mod + "/subsystems/registry": {
		allow:      []string{mod + "/subsystems/values"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/config": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/catalog", mod + "/subsystems/records", mod + "/subsystems/ui", mod + "/defaults/routes", mod + "/data"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noTea...),
	},
	// The runtime peers: terminal (the daemon's PTYs), messaging (the pane
	// mailbox) and filesystem (files and git under one root). None imports a
	// sibling subsystem: they share only subsystems/values. terminal's one
	// import beside it is daemon, whose own dependencies (views, mcpui) come
	// with it; subsystems/clean_room_test.go keeps terminal's own imports
	// off them.
	mod + "/subsystems/terminal": {
		allow:      []string{mod + "/subsystems/values", mod + "/daemon"},
		forbidDeps: append([]string{mod + "/app", mod + "/subsystems/records", mod + "/subsystems/ui", mod + "/subsystems/rendering"}, noTea...),
	},
	mod + "/subsystems/messaging": {
		allow:      []string{mod + "/subsystems/values"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/filesystem": {
		allow:      []string{mod + "/subsystems/values"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
	},
	mod + "/ext/aitoolhost": {
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/aitools": {
		allow:      []string{mod + "/subsystems/values", mod + "/setup", mod + "/ext/aitoolhost"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/serving": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems", mod + "/data"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/caching":       horizontalPeerPolicy,
	mod + "/subsystems/scheduling":    horizontalPeerPolicy,
	mod + "/subsystems/capabilities":  horizontalPeerPolicy,
	mod + "/subsystems/notifications": horizontalPeerPolicy,
	mod + "/subsystems/navigation":    horizontalPeerPolicy,
	mod + "/subsystems/events":        horizontalPeerPolicy,
	mod + "/subsystems/search":        horizontalPeerPolicy,
	// The side-by-side clean-room binary: wires only subsystems/ and data/
	// (subsystems/terminal brings daemon's transitive views/mcpui until ext/daemon
	// splits out in lane:bde62e8ac8b4; allow guarantees zero direct imports).
	mod + "/cmd/mtm-next": {
		allow: []string{
			mod + "/data",
			mod + "/subsystems",
			mod + "/subsystems/config",
			mod + "/subsystems/filesystem",
			mod + "/subsystems/terminal",
			mod + "/subsystems/values",
			ochazuke + "/tea",
			bubbletea,
		},
		forbidDeps: []string{mod + "/app"},
	},
	mod + "/subsystems": {
		allow: []string{
			mod + "/subsystems/values", mod + "/subsystems/viewtree",
			mod + "/subsystems/records", mod + "/subsystems/catalog",
			mod + "/subsystems/actions", mod + "/subsystems/ui", mod + "/subsystems/rendering",
			mod + "/subsystems/registry", mod + "/subsystems/config",
			mod + "/subsystems/messaging", mod + "/subsystems/filesystem",
			mod + "/subsystems/aitools", mod + "/subsystems/serving",
			mod + "/data",
		},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noTea...),
	},
}

func TestDependencyBoundaries(t *testing.T) {
	pkgs := runGoList(t, "list", "-json", "./...")

	// Standard-library membership, including everything tests pull in.
	std := map[string]bool{}
	for _, p := range runGoList(t, "list", "-deps", "-test", "-json", "./...") {
		if p.Standard {
			std[p.ImportPath] = true
		}
	}

	byPath := map[string]pkgInfo{}
	for _, p := range pkgs {
		if p.Error != nil {
			t.Fatalf("package %s error: %s", p.ImportPath, p.Error.Err)
		}
		if p.Incomplete || len(p.DepsErrors) > 0 {
			t.Fatalf("package %s has incomplete metadata or deps errors: %+v", p.ImportPath, p.DepsErrors)
		}
		byPath[p.ImportPath] = p
	}
	for _, req := range []string{"data", "mcpui", "views", "runs", "ext", "ptyhost", "migrate", "handlers", "triage", "app", "cmd/mtm",
		"examples/mcp-agent", "examples/extension-api", "examples/custom-schema"} {
		if _, ok := byPath[mod+"/"+req]; !ok {
			t.Fatalf("required package %q missing from go list ./...", mod+"/"+req)
		}
	}

	for _, p := range pkgs {
		pol, governed := policies[p.ImportPath]
		if strings.HasPrefix(p.ImportPath, examples) {
			continue // examples show the whole surface: they import what they like
		}
		if !governed {
			t.Errorf("unexpected package %q: add a policy to deps_test.go", p.ImportPath)
			continue
		}
		for kind, list := range map[string][]string{"Imports": p.Imports, "TestImports": p.TestImports, "XTestImports": p.XTestImports} {
			for _, imp := range list {
				if imp == "C" {
					t.Errorf("%s %s imports the cgo pseudo-package", p.ImportPath, kind)
				}
				if imp == p.ImportPath || std[imp] { // xtests import their own package
					continue
				}
				if !slices.Contains(pol.allow, imp) {
					t.Errorf("%s %s %q is outside its allowlist %v", p.ImportPath, kind, imp, pol.allow)
				}
			}
		}
		for _, dep := range p.Deps {
			for _, f := range pol.forbidDeps {
				if strings.Contains(dep, f) {
					t.Errorf("%s has forbidden transitive dependency %q", p.ImportPath, dep)
				}
			}
		}
	}
}
