package mcpui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

// extractValues is value -> kind of what a run found.
func extractValues(res *ContextExtractResult) map[string]string {
	out := map[string]string{}
	for _, it := range res.Items {
		out[it.Value] = it.Kind
	}
	return out
}

// TestContextExtractTargets: the clipboard (fake), records of three kinds
// (a task, a note, a pane with its captured screen) and a file each store
// what the rules find, related to the source and the task; a second run of
// each adds nothing.
func TestContextExtractTargets(t *testing.T) {
	f := setup(t)
	note, _, err := f.store.Create(data.CreateInput{Kind: data.KindNote, Fields: map[string]any{
		"title": "Review", "body": "see https://github.com/ofamtools/matomeru/issues/7 and commit 1a2b3c4d",
	}}, owner)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(file, []byte("On branch context-extract\n$ go test ./contextitems\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tools := NewContextTools(f.store)
	tools.ConfigDir = t.TempDir() // no user rules
	tools.Clipboard = func() (string, error) { return "copied https://example.com/docs and owner/repo#9", nil }
	tools.CapturedText = func(_ context.Context, ref core.Ref) (string, bool) {
		if ref == f.pane.Ref() {
			return "error: build failed in ./app", true
		}
		return "", false
	}
	cases := []struct {
		target string
		kind   string
		want   map[string]string
		source *core.Ref
	}{
		{"clipboard", ExtractFromClipboard, map[string]string{"https://example.com/docs": "url", "owner/repo#9": "pr"}, nil},
		{data.RefText(f.task.Ref()), ExtractFromRecord, map[string]string{}, &core.Ref{Kind: data.KindTask, ID: f.task.ID}},
		{data.RefText(note.Ref()), ExtractFromRecord, map[string]string{"https://github.com/ofamtools/matomeru/issues/7": "issue", "1a2b3c4d": "commit"}, &core.Ref{Kind: data.KindNote, ID: note.ID}},
		{data.RefText(f.pane.Ref()), ExtractFromRecord, map[string]string{"error: build failed in ./app": "error"}, &core.Ref{Kind: data.KindPane, ID: f.pane.ID}},
		{file, ExtractFromFile, map[string]string{"context-extract": "branch", "go test ./contextitems": "command"}, nil},
	}
	for _, tc := range cases {
		res, err := tools.Extract(context.Background(), owner, ContextExtractArgs{Target: tc.target, Task: f.task.ID})
		if err != nil {
			t.Fatalf("%s: %v", tc.target, err)
		}
		got := extractValues(res)
		for v, k := range tc.want {
			if got[v] != k {
				t.Errorf("%s: %q is %q, want %q (found %v)", tc.target, v, got[v], k, got)
			}
		}
		if res.TargetKind != tc.kind {
			t.Errorf("%s: target kind %q, want %q", tc.target, res.TargetKind, tc.kind)
		}
		if tc.source != nil && (res.Source == nil || *res.Source != *tc.source) {
			t.Errorf("%s: source %v, want %v", tc.target, res.Source, tc.source)
		}
		for _, it := range res.Items {
			if it.Context == nil {
				t.Fatalf("%s: %q has no record", tc.target, it.Value)
			}
			for _, from := range []*core.Ref{res.Source, {Kind: data.KindTask, ID: f.task.ID}} {
				if from == nil || *from == it.Context.Ref() {
					continue
				}
				rels, _ := f.store.Related(*from, data.RelContext, data.Outgoing)
				if !slices.ContainsFunc(rels, func(r data.Relation) bool { return r.To == it.Context.Ref() }) {
					t.Errorf("%s: %s is not related from %s", tc.target, it.Value, data.RefText(*from))
				}
			}
		}
		again, err := tools.Extract(context.Background(), owner, ContextExtractArgs{Target: tc.target, Task: f.task.ID})
		if err != nil {
			t.Fatal(err)
		}
		if again.Created != 0 || again.Related != 0 || again.Found != res.Found {
			t.Errorf("%s: second run created %d, related %d, found %d (first found %d)", tc.target, again.Created, again.Related, again.Found, res.Found)
		}
	}
	// The file is a context record of its own, the source of its items.
	recs, _ := f.store.FindContextByCanonKey("file\x00" + file)
	if len(recs) != 1 || recs[0].Text("contextKind") != "file" {
		t.Errorf("file record = %+v", recs)
	}
}

// TestContextExtractUserRules: a made-up kind and its rule in the user's
// context_rules.json are found and stored, and the kind joins context's
// contextKind choices.
func TestContextExtractUserRules(t *testing.T) {
	f := setup(t)
	dir := t.TempDir()
	rules := `{"rules": [{"id": "ticket.key", "kind": "ticket", "matcher": "regex", "pattern": "\\bTKT-[0-9]+\\b"}]}`
	if err := os.WriteFile(filepath.Join(dir, ContextRulesFile), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
	box := NewToolbox(f.store, f.r)
	box.Getenv = func(k string) string {
		if k == "MTM_CONFIG_DIR" {
			return dir
		}
		return ""
	}
	raw, _ := json.Marshal(ContextExtractArgs{Target: "fix TKT-42 today"})
	out, err := box.Call(context.Background(), agent, ToolContextExtract, raw)
	if err != nil {
		t.Fatal(err)
	}
	res := out.(*ContextExtractResult)
	if got := extractValues(res); got["TKT-42"] != "ticket" || res.TargetKind != ExtractFromText {
		t.Fatalf("found %v (%s)", got, res.TargetKind)
	}
	if rec := res.Items[0].Context; rec == nil || rec.Text("contextKind") != "ticket" {
		t.Fatalf("stored %+v", res.Items[0].Context)
	}
	schema, _ := f.store.Registry().Get(data.KindContext)
	spec, _ := schema.Field("contextKind")
	if !slices.Contains(spec.Enum, "ticket") || !slices.Contains(spec.Enum, "url") {
		t.Errorf("contextKind choices %v lack ticket or url", spec.Enum)
	}
}
