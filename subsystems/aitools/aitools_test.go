package aitools_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"ofam.dev/matomeru/subsystems/aitools"
	"ofam.dev/matomeru/subsystems/values"
)

func putFile(t *testing.T, base, relative, content string, mode os.FileMode) string {
	t.Helper()
	target := filepath.Join(base, relative)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	return target
}

func newInventory(t *testing.T, home string, opts aitools.Options) *aitools.AITools {
	t.Helper()
	const skill = "---\nname: subsystems\ndescription: >-\n  Fixture description\n  with two lines\nmodes: [discover, build]\n---\n"
	putFile(t, home, ".claude/skills/subsystems/SKILL.md", skill, 0o644)
	putFile(t, home, ".codex/skills/subsystems/SKILL.md", skill, 0o644)
	putFile(t, home, ".claude/agents/subsystem-builder.md", "---\nname: subsystem-builder\n---\n", 0o644)
	putFile(t, home, ".codex/agents/helpers.toml", "name = \"codex-helpers\"\ndescription = \"Codex helper\"\n", 0o644)
	putFile(t, home, ".omp/agent/skills/omp-tool/SKILL.md", "---\nname: omp-tool\n---\n", 0o644)
	putFile(t, home, ".gemini/commands/deploy.toml", "description = \"Deploy command\"\nprompt = \"Run it\"\n", 0o644)
	putFile(t, home, ".gemini/skills/gemini-tool/SKILL.md", "---\nname: gemini-tool\n---\n", 0o644)
	putFile(t, home, ".agents/skills/shared/SKILL.md", "---\nname: shared\n---\n", 0o644)
	putFile(t, home, "hub/ai/tools/helper.md", "---\nname: helper\n---\n", 0o644)
	opts.Home = home
	return aitools.New(opts)
}

func load(t *testing.T, a *aitools.AITools, kind, id string) values.Record {
	t.Helper()
	rec, err := a.Reader().Load(values.Ref{Kind: kind, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestDiscoverEmbeddedAndInstalledTools(t *testing.T) {
	home := t.TempDir()
	tools := newInventory(t, home, aitools.Options{})
	before := tools.Reader().Rev()
	set, err := tools.Discover()
	if err != nil || set.Len() < 12 || tools.Reader().Rev() <= before {
		t.Fatalf("Discover: %d tools, %v", set.Len(), err)
	}
	rec := load(t, tools, aitools.ToolKind, "skill/subsystems")
	want := map[string]string{
		"toolKind": "skill", "source": "both", "harnesses": "claude, codex, matomeru",
		"description": "Fixture description with two lines",
		"modes":       "atomic-api, build, discover, refactor-plan, review, spec",
		"agents":      "architecture-reviewer, subsystem-builder, subsystem-researcher",
	}
	for field, expected := range want {
		if got := rec.Field(field).DisplayText(); got != expected {
			t.Errorf("%s = %q, want %q", field, got, expected)
		}
	}
	for _, test := range []struct{ id, harness, source string }{
		{"agent/subsystem-builder", "claude, matomeru", "both"},
		{"agent/architecture-reviewer", "matomeru", "builtin"},
		{"agent/codex-helpers", "codex", "system"},
		{"skill/omp-tool", "omp", "system"},
		{"skill/gemini-tool", "gemini", "system"},
		{"command/deploy", "gemini", "system"},
		{"tool/helper", "hub", "system"},
		{"tool/ofam-rules", "matomeru", "builtin"},
	} {
		got := load(t, tools, aitools.ToolKind, test.id)
		if got.Field("harnesses").DisplayText() != test.harness || got.Field("source").DisplayText() != test.source {
			t.Errorf("%s: %v", test.id, got.Raw())
		}
	}
	spec := values.QuerySpec{
		Kind: aitools.ToolKind, Where: values.Map{"source": "system"}, SortBy: "name", Page: values.NewPagination(1, 2),
	}
	page, err := tools.Reader().Query(spec)
	if err != nil || page.Len() != 2 || !page.HasNext() {
		t.Fatalf("system page: %d of %d, %v", page.Len(), page.TotalItems(), err)
	}
	second, err := page.NextPage()
	if err != nil || second.PageNumber() != 2 || second.TotalItems() != page.TotalItems() {
		t.Fatalf("next page: %v %v", second, err)
	}
	filtered, err := tools.Reader().Query(values.QuerySpec{Kind: aitools.ToolKind, Query: "fixture description", Page: values.NewPagination(1, 1)})
	if err != nil || filtered.TotalItems() != 1 {
		t.Fatalf("filtered: %d %v", filtered.TotalItems(), err)
	}
	putFile(t, home, ".claude/skills/fresh/SKILL.md", "", 0o644)
	if _, err := tools.Discover(); err != nil {
		t.Fatal(err)
	}
	load(t, tools, aitools.ToolKind, "skill/fresh")
}

type spawnFunc func(aitools.Launch) (string, error)

func (f spawnFunc) Spawn(launch aitools.Launch) (string, error) { return f(launch) }

type execFunc func([]string) error

func (f execFunc) Run(argv []string) error { return f(argv) }

func TestInvokeRecordsLaunchAndRelatedArtifacts(t *testing.T) {
	home := t.TempDir()
	var launches []aitools.Launch
	tools := newInventory(t, home, aitools.Options{Spawner: spawnFunc(func(l aitools.Launch) (string, error) {
		launches = append(launches, l)
		if l.Model == "bad" {
			return "", errors.New("spawn failed")
		}
		return "pane-123", nil
	})})
	tool := load(t, tools, aitools.ToolKind, "skill/subsystems")
	spec := aitools.RunSpec{
		Tool: tool.Ref(), Mode: "build", BaseDir: home, Subdirs: []string{"one", "two, part", "one"},
		Harness: "codex", Model: "example", Prompt: "Draft a summary.",
	}
	run, err := tools.Invoke(spec)
	if err != nil || run.Field("runStatus").DisplayText() != "running" || run.Field("paneId").DisplayText() != "pane-123" || len(launches) != 1 {
		t.Fatalf("Invoke: %v %v (%d launches)", run.Raw(), err, len(launches))
	}
	l := launches[0]
	expectedArgv := []string{"--model", "example", "--add-dir", filepath.Join(home, "one"), "--add-dir", filepath.Join(home, "two, part")}
	if l.Cwd != home || l.RunID != run.Ref().ID || filepath.Base(l.Argv[0]) != "codex" || !slices.Equal(l.Argv[1:], expectedArgv) ||
		!strings.Contains(l.Prompt, "mode \"build\"") || !strings.Contains(l.Prompt, spec.Prompt) {
		t.Fatalf("bad launch: %+v", l)
	}
	for _, uri := range []string{"docs/report.md", "https://example.org/report"} {
		if _, err := tools.RecordArtifact(run.Ref().ID, uri, ""); err != nil {
			t.Fatal(err)
		}
	}
	run = load(t, tools, aitools.RunKind, run.Ref().ID)
	if run.Field("artifactCount").DisplayText() != "2" || run.Related(aitools.ArtifactKind).Len() != 2 {
		t.Fatalf("artifact count/relationship: %v", run.Raw())
	}
	art, _ := run.Related(aitools.ArtifactKind).First()
	if art.Field("uri").DisplayText() != filepath.Join(home, "docs", "report.md") || art.Related(aitools.RunKind).Len() != 1 {
		t.Errorf("bad artifact: %v", art.Raw())
	}
	spec.Model = "bad"
	failed, err := tools.Invoke(spec)
	if err == nil || failed.Field("runStatus").DisplayText() != "failed" || failed.Field("error").DisplayText() != "spawn failed" {
		t.Errorf("failed launch wasn't tracked: %v %v", failed.Raw(), err)
	}
}

func TestDraftCannotLaunchTwiceConcurrently(t *testing.T) {
	begin, release := make(chan struct{}), make(chan struct{})
	tools := newInventory(t, t.TempDir(), aitools.Options{Spawner: spawnFunc(func(l aitools.Launch) (string, error) {
		close(begin)
		<-release
		return "pane", nil
	})})
	tool := load(t, tools, aitools.ToolKind, "skill/subsystems")
	draft, err := tools.Prepare(aitools.RunSpec{Tool: tool.Ref(), Harness: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var firstErr error
	wg.Go(func() { _, firstErr = tools.Start(draft.Ref()) })
	<-begin
	if _, err = tools.Start(draft.Ref()); err == nil {
		t.Error("second launch of the same draft succeeded")
	}
	close(release)
	wg.Wait()
	if firstErr != nil {
		t.Fatal(firstErr)
	}
}

func TestHandlerRankingAndDispatch(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	mtm := putFile(t, bin, "mtm", "", 0o755)
	viewer := putFile(t, bin, "o-view", "", 0o755)
	md := putFile(t, bin, "o-md", "", 0o755)
	putFile(t, bin, "o-callmap", "", 0o755)
	var dispatched []string
	tools := newInventory(t, home, aitools.Options{
		BinDir: bin, Editor: "code --wait", GOOS: "darwin",
		ExecRunner: execFunc(func(argv []string) error { dispatched = argv; return nil }),
	})
	run, err := tools.Prepare(aitools.RunSpec{BaseDir: home})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		uri   string
		order []string
		id    string
		argv  []string
	}{
		{"page.html", []string{"mtm-web", "browser", "editor", "ofam", "ofam/mtm", "reveal"}, "", []string{mtm, "web", "open", filepath.Join(home, "page.html")}},
		{"guide.md", []string{"mtm-web", "editor", "ofam", "ofam/o-view", "ofam/mtm", "reveal"}, "ofam", []string{md, "open", filepath.Join(home, "guide.md")}},
		{"hello.go", []string{"editor", "ofam", "ofam/o-view", "reveal"}, "editor", []string{"code", "--wait", filepath.Join(home, "hello.go")}},
		{"spec.json", []string{"editor", "ofam", "reveal"}, "ofam", []string{viewer, filepath.Join(home, "spec.json")}},
		{"https://example.org", []string{"browser"}, "", []string{"open", "https://example.org"}},
		{"file:///tmp/a%20b.go", []string{"editor", "ofam", "ofam/o-view", "reveal"}, "reveal", []string{"open", "-R", "/tmp/a b.go"}},
	} {
		t.Run(test.uri, func(t *testing.T) {
			artifact, err := tools.RecordArtifact(run.Ref().ID, test.uri, "")
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, handler := range tools.HandlersFor(artifact.Field("uri").DisplayText()) {
				ids = append(ids, handler.ID())
			}
			if !slices.Equal(ids, test.order) || artifact.Related(aitools.FileHandlerKind).Len() != len(ids) {
				t.Fatalf("handler order or records = %v, want %v", ids, test.order)
			}
			opened, err := tools.LaunchHandler(artifact.Ref(), test.id)
			if err != nil || !slices.Equal(dispatched, test.argv) {
				t.Fatalf("LaunchHandler = %v, %v, want %v", dispatched, err, test.argv)
			}
			rec := load(t, tools, aitools.FileHandlerKind, fmt.Sprintf("%s/%s", artifact.Ref().String(), opened.ID()))
			if _, err = tools.LaunchHandler(rec.Ref(), ""); err != nil || !slices.Equal(dispatched, test.argv) {
				t.Fatalf("LaunchHandler choice = %v, %v", dispatched, err)
			}
		})
	}
}
