package main

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
	"ofam.dev/oden"
)

// alwaysJSON are the commands whose output is JSON with no flag, and why:
// their output is a machine protocol or a file's own format, not a report
// for a person. Every other command prints text unless asked for JSON.
var alwaysJSON = map[string]string{
	"mcp call":      "prints the MCP tool's result, the same answer the MCP gateway gives",
	"mcp serve":     "speaks JSON-RPC 2.0 on stdin and stdout",
	"config export": "prints the settings and bindings in their file format (JSON, or JSON lines with --jsonl)",
	"catalog":       "oden machine builtin: the schema-1 catalog other bins read",
	"commands":      "oden machine builtin: the command registry as JSON",
	"state":         "oden machine builtin: command rows as JSON lines",
	// oden's command list|show|state builtin is shadowed in mtm by the
	// command noun (o-cmds records), which prints text like every noun.
}

// notRunBare are the commands the walk does not run with no arguments, and
// why: they start or reach processes, the network or the machine's files.
// Their output still goes through emit; TestJSONOnlyWhenAsked checks it.
var notRunBare = map[string]string{
	"daemon":           "starts, stops or talks to the daemon process",
	"pane":             "live pane verbs talk to the daemon",
	"msg":              "the mailbox wakes panes through the daemon",
	"message":          "the mailbox wakes panes through the daemon",
	"agent hook":       "hook protocol on stdin, sent to the daemon",
	"agent state":      "hook protocol, sent to the daemon",
	"agent wait":       "blocks until an agent finishes",
	"web":              "opens a browser or the daemon's web server",
	"setup":            "installs rules, skills and hooks into HOME",
	"backup":           "zips the installed binaries",
	"extension":        "discovers, installs and runs PATH binaries",
	"smoke":            "a scripted TUI run (TestSmokeAndHelp)",
	"--smoke":          "a scripted TUI run (TestSmokeAndHelp)",
	"mcp serve":        "reads JSON-RPC from stdin until it closes",
	"refiner run":      "dispatches raw work to a model harness",
	"repo":             "runs git over the configured repos",
	"branch sync":      "runs gh",
	"pr sync":          "runs gh",
	"clip":             "uses the system clipboard",
	"harness":          "probes harness binaries",
	"config edit":      "opens $EDITOR",
	"hook test":        "runs hook rules",
	"format-test":      "reads go test JSON from stdin",
	"test-format":      "reads go test JSON from stdin",
	"help":             "help text, not a value",
	"version":          "prints the version line (TestVersion)",
	"info":             "oden builtin: describes the bin",
	"which":            "oden builtin: resolves one word",
	"migrate":          "needs --from",
	"work-ideas":       "calls work-idea tools that dispatch agents",
	"task queue":       "dispatches agents",
	"task dispatch":    "dispatches agents",
	"context official": "reads project files",
}

// walkEnv isolates the walk: temp HOME, config, data and socket, an empty
// PATH (no externals, no git, gh or open), no pane or MCP URL.
func walkEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "MTM_CONFIG_DIR"} {
		p := filepath.Join(dir, strings.ToLower(key))
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, p)
	}
	empty := filepath.Join(dir, "bin")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", empty)
	t.Setenv("MTM_SOCKET", filepath.Join(dir, "absent.sock"))
	t.Setenv("MTM_PANE_ID", "")
	t.Setenv("MTM_MCP_URL", "")
	t.Setenv("MTM_NO_AUTO_SETUP", "1")
	t.Setenv("ODEN_DISCOVER_CACHE", "off")
	t.Setenv(oden.EnvFormat, "")
	t.Setenv("EDITOR", "")
	return filepath.Join(dir, "mtm.db")
}

// commandPaths is every leaf command of the mtm CLI, as the words that run it.
func commandPaths(t *testing.T, db string) [][]string {
	t.Helper()
	a := newCLIApp(globalOpts{db: db}, nil, func() {}, strings.NewReader(""), io.Discard, io.Discard)
	var out [][]string
	var walk func(prefix []string, c oden.Command)
	walk = func(prefix []string, c oden.Command) {
		path := append(append([]string{}, prefix...), c.Name)
		if c.Children == nil {
			out = append(out, path)
			return
		}
		for _, child := range c.Children {
			walk(path, child)
		}
	}
	for _, e := range a.Catalog().Entries {
		if e.Kind == oden.KindInline && e.Command != nil {
			walk(nil, *e.Command)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.Join(out[i], " ") < strings.Join(out[j], " ") })
	return out
}

// reasonFor finds the longest prefix of path in reasons.
func reasonFor(reasons map[string]string, path []string) string {
	for n := len(path); n > 0; n-- {
		if why, ok := reasons[strings.Join(path[:n], " ")]; ok {
			return why
		}
	}
	return ""
}

func runQuiet(db string, args ...string) (string, int) {
	var out bytes.Buffer
	code := run(append([]string{"--db", db}, args...), strings.NewReader(""), &out, io.Discard)
	return out.String(), code
}

// jsonDocs reports whether text is one or more JSON values and nothing else.
func jsonDocs(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	dec := json.NewDecoder(strings.NewReader(text))
	for {
		var v any
		err := dec.Decode(&v)
		if err == io.EOF {
			return true
		}
		if err != nil {
			return false
		}
	}
}

// jsonShape is text's JSON with every leaf value dropped: its kinds and keys.
func jsonShape(text string) string {
	var v any
	if json.Unmarshal([]byte(text), &v) != nil {
		return "not JSON"
	}
	var shape func(any) any
	shape = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			out := map[string]any{}
			for k, val := range x {
				out[k] = shape(val)
			}
			return out
		case []any:
			if len(x) == 0 {
				return []any{}
			}
			return []any{shape(x[0])}
		}
		return "leaf"
	}
	b, _ := json.Marshal(shape(v))
	return string(b)
}

// looksJSON reports whether text is a JSON object or array: what a person
// should never get without asking.
func looksJSON(text string) bool {
	s := strings.TrimSpace(text)
	return (strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[")) && jsonDocs(s)
}

// TestEveryCommandTextByDefault walks every command of the CLI. Each one
// that runs with no arguments must print text by default and JSON with
// --json, the same bytes as --format json; the ones in alwaysJSON print
// JSON either way.
func TestEveryCommandTextByDefault(t *testing.T) {
	db := walkEnv(t)
	paths := commandPaths(t, db)
	if len(paths) < 100 {
		t.Fatalf("the walk found %d commands; the catalog did not load", len(paths))
	}
	var ran, needArgs, skipped []string
	for _, path := range paths {
		name := strings.Join(path, " ")
		if why := reasonFor(notRunBare, path); why != "" {
			skipped = append(skipped, name)
			continue
		}
		text, code := runQuiet(db, path...)
		if code != 0 {
			needArgs = append(needArgs, name)
			continue
		}
		ran = append(ran, name)
		if why := reasonFor(alwaysJSON, path); why != "" {
			if !jsonDocs(text) {
				t.Errorf("mtm %s should stay JSON (%s):\n%s", name, why, text)
			}
			continue
		}
		js, jcode := runQuiet(db, append(path, "--json")...)
		if jcode != 0 {
			t.Errorf("mtm %s --json: exit %d", name, jcode)
			continue
		}
		if !jsonDocs(js) {
			t.Errorf("mtm %s --json is not JSON:\n%s", name, js)
		}
		if looksJSON(text) {
			t.Errorf("mtm %s prints JSON without --json:\n%s", name, text)
		}
		// A write makes a new record each run, so the two answers match in
		// shape (the same keys), not in ids and times.
		if fj, _ := runQuiet(db, append(path, "--format", "json")...); jsonShape(fj) != jsonShape(js) {
			t.Errorf("mtm %s: --format json and --json differ:\n%s\n---\n%s", name, fj, js)
		}
	}
	t.Logf("%d commands: %d ran bare (text by default, JSON with --json), %d need arguments, %d not run bare (notRunBare)",
		len(paths), len(ran), len(needArgs), len(skipped))
	t.Logf("ran: %s", strings.Join(ran, ", "))
	t.Logf("need arguments: %s", strings.Join(needArgs, ", "))
	t.Logf("not run bare: %s", strings.Join(skipped, ", "))
	if len(ran) < 30 {
		t.Fatalf("only %d commands ran bare: %v", len(ran), ran)
	}
}

// TestRecordTextAndJSON checks the three text forms on one noun's verbs
// (every noun shares them): a write's confirmation line with the id, a
// record's every property as a line, a list's table with the id; and that
// --json is the record exactly as printJSON writes it.
func TestRecordTextAndJSON(t *testing.T) {
	db := walkEnv(t)
	c := cli{t: t, db: db}
	made := decode[record](t, c.json("task", "create", "--title", "Text <first>", "--field", "priority=P1"))

	if got := c.ok("task", "create", "--title", "Second"); !regexp.MustCompile(`^created task:\S+  Second\n$`).MatchString(got) {
		t.Fatalf("create prints %q, want a confirmation line with the id", got)
	}
	if got := c.ok("task", "star", made.ID); got != "starred task:"+made.ID+"  Text <first>\n" {
		t.Fatalf("star prints %q", got)
	}

	shown := c.ok("task", "get", made.ID)
	store, err := openStore(db)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := store.GetCurrent(core.Ref{Kind: data.KindTask, ID: made.ID})
	if err != nil {
		t.Fatal(err)
	}
	props := recordProperties(store, *rec)
	var want bytes.Buffer
	if err := printJSON(&want, rec); err != nil {
		t.Fatal(err)
	}
	store.Close()
	if !strings.HasPrefix(shown, "id ") || !strings.Contains(shown, made.ID) {
		t.Fatalf("get text does not start with the id:\n%s", shown)
	}
	for _, f := range props {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(f.Key) + `( |$)`).MatchString(shown) {
			t.Errorf("get text has no %s line:\n%s", f.Key, shown)
		}
	}
	for _, name := range data.UniversalFieldNames() {
		if _, ok := props.Get(name); !ok {
			t.Errorf("text leaves out the universal property %s", name)
		}
	}
	if got := c.ok("task", "get", made.ID, "--json"); got != want.String() {
		t.Fatalf("get --json is not printJSON's bytes:\n%s\nwant\n%s", got, want.String())
	}

	list := c.ok("task", "list")
	if !strings.HasPrefix(list, "ID ") || !strings.Contains(list, made.ID) || !strings.Contains(list, "Text <first>") {
		t.Fatalf("list text:\n%s", list)
	}
	if all := c.ok("task", "list", "--columns", "all"); !strings.Contains(all, "CREATEDAT") {
		t.Fatalf("--columns all leaves out properties:\n%s", all)
	}
	if picked := c.ok("task", "list", "--columns", "id,priority"); !strings.HasPrefix(picked, "ID") || !strings.Contains(picked, "P1") || strings.Contains(picked, "TITLE") {
		t.Fatalf("--columns id,priority:\n%s", picked)
	}
	if rows := decode[[]record](t, c.json("task", "list")); len(rows) != 2 {
		t.Fatalf("list --json = %v", rows)
	}

	// A ref reads as its record's label with kind:id beside it, in get and
	// list text; --json keeps the stored {kind, id}.
	child := decode[record](t, c.json("task", "create", "--title", "Child", "--field", "parent=task:"+made.ID))
	named := "Text <first> (task:" + made.ID + ")"
	if got := c.ok("task", "get", child.ID); !regexp.MustCompile(`(?m)^parent +` + regexp.QuoteMeta(named) + `$`).MatchString(got) {
		t.Fatalf("get text does not name the parent:\n%s", got)
	}
	if got := c.ok("task", "list", "--columns", "id,parent"); !strings.Contains(got, named) {
		t.Fatalf("list text does not name the parent:\n%s", got)
	}
	if got := c.json("task", "get", child.ID); !strings.Contains(got, `"id": "`+made.ID+`"`) || strings.Contains(got, "Text <first> (") {
		t.Fatalf("get --json changed the parent value:\n%s", got)
	}
}

// TestJSONOnlyWhenAsked holds every command to one output path: in the
// CLI's code, JSON is written only by emit (oden.Print), or inside a branch
// that asked for it (a condition on the format or --json), or by a command
// in alwaysJSON (named here by the call's source text).
func TestJSONOnlyWhenAsked(t *testing.T) {
	allowed := map[string]bool{
		"main.go: printJSON(c.Stdout, out)": true, // mcp call: alwaysJSON
	}
	asks := regexp.MustCompile(`(?i)json|Format\(\)|format`)
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "output.go" {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		text := func(n ast.Node) string {
			return string(src[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset])
		}
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			callee := text(call.Fun)
			if callee != "printJSON" && callee != "json.NewEncoder" {
				return true
			}
			if allowed[name+": "+text(call)] {
				return true
			}
			for _, outer := range stack {
				if ifs, ok := outer.(*ast.IfStmt); ok && asks.MatchString(text(ifs.Cond)) {
					return true
				}
			}
			t.Errorf("%s: %s writes JSON the command line did not ask for; print through emit", fset.Position(call.Pos()), text(call))
			return true
		})
	}
}

// TestDocsAskForJSON: a doc, skill or rule that pipes an mtm command to jq
// asks for JSON (--json or --format json), since text is the default.
// mcp call answers JSON either way.
func TestDocsAskForJSON(t *testing.T) {
	piped := regexp.MustCompile(`\bmtm\s+[a-z][^|\n` + "`" + `]*\|\s*jq\b`)
	asks := regexp.MustCompile(`--json\b|--format[ =]json\b|\bmtm\s+mcp\s+call\b`)
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".worktrees", "node_modules", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".md", ".sh", ".tape", ".txt":
		default:
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			for _, m := range piped.FindAllString(line, -1) {
				if !asks.MatchString(m) {
					t.Errorf("%s:%d: %q pipes text to jq; add --json", path, i+1, m)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
