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
	// Bubble Tea is used by the legacy app and the standalone host adapter.
	bubbletea = "charm.land/bubbletea/v2"
	// Examples without an explicit policy are standalone reader programs.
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
	// allowTests adds imports for internal and external test packages.
	allowTests []string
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

const externalDrivers = mod + "/ext/"

// Each driver has explicit importers. Process launch and the standalone UI
// adapter have two designated hosts. A path prefix grants no ownership.
var extOwners = map[string][]string{
	externalDrivers + "git":       {mod + "/subsystems/filesystem"},
	externalDrivers + "exec":      {mod + "/subsystems/filesystem", mod + "/subsystems/aitools"},
	externalDrivers + "daemon":    {mod + "/subsystems/terminal"},
	externalDrivers + "sqlite":    {mod + "/subsystems/records"},
	externalDrivers + "http":      {mod + "/subsystems/serving"},
	externalDrivers + "bubbletea": {mod + "/cmd/mtm-next", mod + "/examples/subsystems-prototype"},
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
	// One pure xterm key protocol shared by both terminal hosts.
	mod + "/internal/terminalkeys": {},
	// PTY sessions: a PTY, a VT emulator and the cursor type of Ochazuke's
	// buffer. It knows nothing of the store, the views or the shell.
	mod + "/ptyhost": {
		allow:      []string{pty, vt, ochazuke + "/buffer", mod + "/internal/terminalkeys"},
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
		allow: []string{
			mod + "/subsystems/values", mod + "/subsystems/caching", mod + "/subsystems/search",
			mod + "/data", externalDrivers + "sqlite", ochazuke + "/core", ochazuke + "/query",
		},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noUI...),
	},
	mod + "/subsystems/catalog": {
		allow:      []string{mod + "/subsystems/values", mod + "/defaults/verbs", mod + "/defaults/routes", mod + "/routes", ochazuke + "/core"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noUI...),
	},
	mod + "/subsystems/actions": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/capabilities", ochazuke + "/trie"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite}, noUI...),
	},
	mod + "/subsystems/ui": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/viewtree", mod + "/defaults/pages", mod + "/internal/config", ochazuke + "/core", ochazuke + "/layout", ochazuke + "/ui"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/subsystems/rendering"}, noTea...),
	},
	mod + "/subsystems/rendering": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/viewtree", ochazuke + "/layout", ochazuke + "/ui", ochazuke + "/buffer"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/subsystems/ui", mod + "/data", sqlite}, noTea...),
	},
	mod + "/subsystems/registry": {
		allow:      []string{mod + "/subsystems/values"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/config": {
		allow: []string{
			mod + "/subsystems/values", mod + "/subsystems/catalog", mod + "/subsystems/records",
			mod + "/subsystems/ui", mod + "/subsystems/events", mod + "/subsystems/search",
			mod + "/defaults/routes", mod + "/data",
		},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui"}, noTea...),
	},
	// The runtime peers exchange values. The terminal daemon adapter uses
	// the existing daemon client, which still brings its server dependencies.
	mod + "/subsystems/terminal": {
		allow: []string{mod + "/subsystems/values", externalDrivers + "daemon", mod + "/internal/terminalkeys"},
		// The integration test starts a real daemon and seeds its PTY.
		allowTests: []string{mod + "/daemon"},
		forbidDeps: append([]string{mod + "/app", mod + "/subsystems/records", mod + "/subsystems/ui", mod + "/subsystems/rendering"}, noTea...),
	},
	mod + "/subsystems/decks": {
		allow: []string{
			mod + "/subsystems/values", mod + "/subsystems/search",
			mod + "/subsystems/messaging", mod + "/subsystems/events",
		},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", externalDrivers, sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/messaging": {
		allow:      []string{mod + "/subsystems/values"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/filesystem": {
		allow:      []string{mod + "/subsystems/values", externalDrivers + "git", externalDrivers + "exec"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
	},
	externalDrivers + "git": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	externalDrivers + "exec": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	externalDrivers + "daemon": {
		allow:      []string{mod + "/daemon"},
		forbidDeps: append([]string{mod + "/app", mod + "/subsystems"}, noTea...),
	},
	externalDrivers + "sqlite": {
		allow:      []string{mod + "/data"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/subsystems"}, noUI...),
	},
	externalDrivers + "http": {
		forbidDeps: []string{mod, ochazuke, sqlite, bubbletea},
	},
	externalDrivers + "bubbletea": {
		allow:      []string{bubbletea, ochazuke + "/tea"},
		forbidDeps: []string{mod},
	},
	mod + "/subsystems/aitools": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/filesystem", mod + "/setup", externalDrivers + "exec"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", mod + "/daemon", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/serving": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems", mod + "/subsystems/decks", mod + "/data", externalDrivers + "http"},
		forbidDeps: append([]string{mod + "/app", mod + "/views", mod + "/mcpui", mod + "/data", sqlite, ochazuke}, noUI...),
	},
	mod + "/subsystems/caching":       horizontalPeerPolicy,
	mod + "/subsystems/scheduling":    horizontalPeerPolicy,
	mod + "/subsystems/capabilities":  horizontalPeerPolicy,
	mod + "/subsystems/notifications": horizontalPeerPolicy,
	mod + "/subsystems/navigation":    horizontalPeerPolicy,
	mod + "/subsystems/events":        horizontalPeerPolicy,
	mod + "/subsystems/search":        horizontalPeerPolicy,
	mod + "/subsystems/checklists": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/search", mod + "/subsystems/events"},
		allowTests: []string{mod + "/data", mod + "/subsystems", mod + "/subsystems/config"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/subsystems/refiner": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/messaging", mod + "/subsystems/events"},
		allowTests: []string{mod + "/data", mod + "/subsystems", mod + "/subsystems/config", mod + "/subsystems/records"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/subsystems/queue": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/events"},
		allowTests: []string{mod + "/data", mod + "/subsystems", mod + "/subsystems/config", mod + "/subsystems/records"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/subsystems/reminders": {
		allow:      []string{mod + "/subsystems/values", mod + "/subsystems/events"},
		allowTests: []string{mod + "/data", mod + "/subsystems/config", mod + "/subsystems/records"},
		forbidDeps: horizontalPeerPolicy.forbidDeps,
	},
	mod + "/cmd/mtm-next": {
		allow: []string{
			mod + "/subsystems",
			mod + "/subsystems/config",
			mod + "/subsystems/filesystem",
			mod + "/subsystems/records",
			mod + "/subsystems/terminal",
			mod + "/subsystems/decks",
			mod + "/subsystems/values",
			externalDrivers + "bubbletea",
		},
		forbidDeps: []string{mod + "/app"},
	},
	mod + "/examples/subsystems-prototype": {
		allow: []string{
			mod + "/subsystems",
			mod + "/subsystems/records",
			mod + "/subsystems/values",
			externalDrivers + "bubbletea",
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
			mod + "/subsystems/decks", mod + "/subsystems/events",
			mod + "/subsystems/navigation", mod + "/subsystems/notifications", mod + "/subsystems/scheduling",
			mod + "/data",
		},
		allowTests: []string{mod + "/daemon", mod + "/subsystems/terminal"},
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
		if !governed && strings.HasPrefix(p.ImportPath, examples) {
			continue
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
				allowedInTest := kind != "Imports" && slices.Contains(pol.allowTests, imp)
				if !slices.Contains(pol.allow, imp) && !allowedInTest {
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

// TestExtBoundary enforces exact ownership across every package in the
// module, including examples and both forms of Go test package.
func TestExtBoundary(t *testing.T) {
	found := make(map[string]bool)
	for _, pkg := range runGoList(t, "list", "-json", "./...") {
		found[pkg.ImportPath] = true
		if strings.HasPrefix(pkg.ImportPath, externalDrivers) && len(extOwners[pkg.ImportPath]) == 0 {
			t.Errorf("external driver %q has no designated owner", pkg.ImportPath)
		}
		for _, imports := range [][]string{pkg.Imports, pkg.TestImports, pkg.XTestImports} {
			for _, dependency := range imports {
				if !extImportAllowed(pkg.ImportPath, dependency) {
					t.Errorf("%s imports external driver %q, whose only owners are %v",
						pkg.ImportPath, dependency, extOwners[dependency])
				}
			}
		}
	}
	for driver, owners := range extOwners {
		if !found[driver] {
			t.Errorf("external driver %q is missing from go list", driver)
		}
		for _, owner := range owners {
			if !found[owner] {
				t.Errorf("owner %q of external driver %q does not exist", owner, driver)
			}
		}
	}

	t.Run("exact ownership", func(t *testing.T) {
		for _, tc := range []struct {
			name, importer, driver string
			allowed                bool
		}{
			{"filesystem owns git", "/subsystems/filesystem", "git", true},
			{"AI tools own exec", "/subsystems/aitools", "exec", true},
			{"example hosts Bubble Tea", "/examples/subsystems-prototype", "bubbletea", true},
			{"values", "/subsystems/values", "git", false},
			{"sibling subsystem", "/subsystems/terminal", "git", false},
			{"subsystems root", "/subsystems", "git", false},
			{"feature code", "/app", "git", false},
			{"other example", "/examples/mcp-agent", "bubbletea", false},
			{"other driver", "/ext/git", "exec", false},
			{"owner subpackage", "/subsystems/filesystem/internal", "git", false},
			{"driver subpackage", "/subsystems/filesystem", "git/internal", false},
			{"unregistered driver", "/subsystems/filesystem", "new-driver", false},
		} {
			if got := extImportAllowed(mod+tc.importer, externalDrivers+tc.driver); got != tc.allowed {
				t.Errorf("%s: allowed = %t, want %t", tc.name, got, tc.allowed)
			}
		}
	})
}

func extImportAllowed(importer, dependency string) bool {
	return !strings.HasPrefix(dependency, externalDrivers) || slices.Contains(extOwners[dependency], importer)
}
