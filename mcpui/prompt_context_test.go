package mcpui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// promptContextFixture is a project with one context item per mark (official,
// pinned, starred) and one plain item, and a toolbox whose config dir is temp.
type promptContextFixture struct {
	store   *data.Store
	project string
	box     *Toolbox
	rt      *fakePaneRuntime
	dir     string
}

func newPromptContextFixture(t *testing.T) promptContextFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	actor := core.Actor{Kind: "agent", ID: "test"}
	proj, _, err := store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Portal"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	add := func(title string, fields map[string]any) *data.Record {
		f := map[string]any{"title": title, "value": "https://example.com/" + strings.ToLower(title), "task": proj.Ref()}
		for k, v := range fields {
			f[k] = v
		}
		rec, _, err := store.Create(data.CreateInput{Kind: data.KindContext, Fields: f}, actor)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Relate(data.RelateInput{From: proj.Ref(), Kind: data.RelContext, To: rec.Ref()}, actor); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	add("OfficialDoc", map[string]any{"official": true})
	add("PinnedDoc", map[string]any{"pinned": true})
	starred := add("StarredDoc", nil)
	if _, _, err := store.Star(starred.Ref(), actor); err != nil {
		t.Fatal(err)
	}
	add("PlainDoc", nil)

	dir := t.TempDir()
	rt := &fakePaneRuntime{lines: map[string][]string{}}
	box := NewToolbox(store, nil)
	box.Getenv = func(k string) string {
		if k == "MTM_CONFIG_DIR" {
			return dir
		}
		return ""
	}
	box.Panes.Runtime = rt
	return promptContextFixture{store: store, project: proj.ID, box: box, rt: rt, dir: dir}
}

func (f promptContextFixture) settings(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, "settings.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f promptContextFixture) spawn(t *testing.T, args map[string]any) string {
	t.Helper()
	args["harness"], args["cwd"], args["project"] = "zsh", "/tmp", f.project
	raw, _ := json.Marshal(args)
	out, err := f.box.Call(context.Background(), core.Actor{Kind: "agent", ID: "test"}, ToolPaneSpawn, raw)
	if err != nil {
		t.Fatal(err)
	}
	res := out.(PaneSpawnResult)
	if got := string(f.rt.written[res.Pane.ID]); got != res.Prompt+"\r" {
		t.Fatalf("delivered %q, result prompt %q", got, res.Prompt)
	}
	return res.Prompt
}

func wantDocs(t *testing.T, prompt string, want map[string]bool) {
	t.Helper()
	for doc, in := range want {
		if strings.Contains(prompt, doc) != in {
			t.Errorf("%s in prompt = %v, want %v:\n%s", doc, !in, in, prompt)
		}
	}
}

// One case per agents.promptContext value (and the auto-inject switch), all
// through pane.spawn, the one MCP/CLI agent start.
func TestPaneSpawnPromptContextSetting(t *testing.T) {
	cases := []struct {
		name, settings string
		args           map[string]any
		want           map[string]bool
	}{
		{name: "default official+pinned+starred", want: map[string]bool{"OfficialDoc": true, "PinnedDoc": true, "StarredDoc": true, "PlainDoc": false}},
		{name: "official", settings: `{"agents.promptContext":"official"}`, want: map[string]bool{"OfficialDoc": true, "PinnedDoc": false, "StarredDoc": false}},
		{name: "none", settings: `{"agents.promptContext":"none"}`, want: map[string]bool{"OfficialDoc": false, "## Project Context": false}},
		{name: "auto-inject off", settings: `{"context.autoInjectProjectContext":false}`, want: map[string]bool{"OfficialDoc": false}},
		{name: "per-spawn override", settings: `{"agents.promptContext":"none"}`, args: map[string]any{"promptContext": "starred"}, want: map[string]bool{"StarredDoc": true, "OfficialDoc": false}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newPromptContextFixture(t)
			if tc.settings != "" {
				f.settings(t, tc.settings)
			}
			args := map[string]any{"prompt": "do the work"}
			for k, v := range tc.args {
				args[k] = v
			}
			prompt := f.spawn(t, args)
			if !strings.HasSuffix(prompt, "do the work") {
				t.Fatalf("prompt lost its body: %q", prompt)
			}
			wantDocs(t, prompt, tc.want)
		})
	}
}

// A prompt that already carries the block (a queue or thread handoff) is not
// given a second copy.
func TestPaneSpawnPromptContextNotDuplicated(t *testing.T) {
	f := newPromptContextFixture(t)
	block, err := f.store.PromptContextBlock(f.project, "")
	if err != nil || block == "" {
		t.Fatalf("block = %q, %v", block, err)
	}
	prompt := f.spawn(t, map[string]any{"prompt": "# Queue Handoff\n\n" + block + "\nwork"})
	if n := strings.Count(prompt, data.PromptContextHeading); n != 1 {
		t.Fatalf("heading count = %d:\n%s", n, prompt)
	}
}
