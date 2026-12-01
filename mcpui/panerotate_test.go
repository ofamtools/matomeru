package mcpui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

// fakeHandoffRunner records every request and answers with a numbered body.
type fakeHandoffRunner struct {
	mu   sync.Mutex
	reqs []HandoffRequest
}

func (f *fakeHandoffRunner) Summarize(_ context.Context, req HandoffRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	return "# Handoff v" + string(rune('0'+len(f.reqs))) + "\n\nNext steps: ship it.", nil
}

func (f *fakeHandoffRunner) calls() []HandoffRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]HandoffRequest(nil), f.reqs...)
}

// handoffFixture is a store, a pane with a transcript file, and PaneTools
// whose handoff manager uses a fake summarizer and a temp directory.
type handoffFixture struct {
	store      *data.Store
	box        *Toolbox
	rt         *fakePaneRuntime
	runner     *fakeHandoffRunner
	pane       *data.Record
	transcript string
	now        time.Time
	settings   config.HandoffSettings
}

func newHandoffFixture(t *testing.T) *handoffFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	dir := t.TempDir()
	f := &handoffFixture{
		store:      store,
		rt:         &fakePaneRuntime{lines: map[string][]string{}},
		runner:     &fakeHandoffRunner{},
		transcript: filepath.Join(dir, "session.jsonl"),
		now:        time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
		settings:   config.HandoffSettings{Auto: true, Harness: "claude-fable", EveryTurns: 3, OnBudgetWarn: true},
	}
	f.appendTranscript(t, "user: build the rotate verb\n")
	f.pane, _, err = store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{
		"title": "Rotate work", "harness": "claude", "cwd": "/tmp/rotate-repo", "transcriptPath": f.transcript,
	}}, core.Actor{Kind: "agent", ID: "coord"})
	if err != nil {
		t.Fatal(err)
	}
	f.box = NewToolbox(store, nil)
	f.box.Panes.Runtime = f.rt
	h := f.box.Panes.Handoffs
	h.Runner = f.runner
	h.Dir = filepath.Join(dir, "handoffs")
	h.Clock = func() time.Time { return f.now }
	h.Settings = func() config.HandoffSettings { return f.settings }
	return f
}

func (f *handoffFixture) appendTranscript(t *testing.T, text string) {
	t.Helper()
	file, err := os.OpenFile(f.transcript, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func (f *handoffFixture) call(t *testing.T, tool string, args map[string]any, into any) {
	t.Helper()
	raw, _ := json.Marshal(args)
	out, err := f.box.Call(context.Background(), core.Actor{Kind: "agent", ID: "coord"}, tool, raw)
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	b, _ := json.Marshal(out)
	if err := json.Unmarshal(b, into); err != nil {
		t.Fatalf("%s result: %v", tool, err)
	}
}

func TestPaneDeprecateAndUndeprecate(t *testing.T) {
	f := newHandoffFixture(t)

	var res PaneStateResult
	f.call(t, ToolPaneDeprecate, map[string]any{"pane": f.pane.ID}, &res)
	if !data.IsPaneDeprecated(res.Pane) || res.Pane.IsArchived() {
		t.Fatalf("deprecated pane = state %q archived %v", res.Pane.Text(data.FieldPaneState), res.Pane.IsArchived())
	}
	// Deprecated is not archived: the pane stays in the default listing.
	listed, err := f.store.Query(data.Query{Kind: data.KindPane})
	if err != nil || len(listed.Items) != 1 {
		t.Fatalf("deprecated pane is not listed: %v %v", listed.Items, err)
	}
	// Sending to it is never refused; the result only carries a notice.
	var sent PaneSendResult
	f.call(t, ToolPaneSend, map[string]any{"pane": f.pane.ID, "text": "hi"}, &sent)
	if string(f.rt.written[f.pane.ID]) != "\x1b[200~hi\x1b[201~\r" || !strings.Contains(sent.Notice, "deprecated") {
		t.Fatalf("send to deprecated pane: wrote %q, notice %q", f.rt.written[f.pane.ID], sent.Notice)
	}

	f.call(t, ToolPaneUndeprecate, map[string]any{"pane": f.pane.ID}, &res)
	if data.IsPaneDeprecated(res.Pane) {
		t.Fatalf("undeprecate left state %q", res.Pane.Text(data.FieldPaneState))
	}
}

func TestPaneRotateHandsOffToAFreshPane(t *testing.T) {
	f := newHandoffFixture(t)
	actor := core.Actor{Kind: "agent", ID: "coord"}
	project, _, err := f.store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Matomeru"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	task, _, err := f.store.Create(data.CreateInput{Kind: data.KindTask, Fields: map[string]any{"title": "Wave 0", "parent": project.Ref()}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	lane, _, err := f.store.Create(data.CreateInput{Kind: data.KindLane, Fields: map[string]any{"title": "D7e", "laneStatus": "running"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.store.Patch(data.PatchInput{Ref: f.pane.Ref(), Fields: map[string]any{"task": task.Ref()}}, actor); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.store.Relate(data.RelateInput{From: lane.Ref(), Kind: data.RelClaim, To: f.pane.Ref()}, actor); err != nil {
		t.Fatal(err)
	}
	// A finished lane stays with the old pane.
	doneLane, _, err := f.store.Create(data.CreateInput{Kind: data.KindLane, Fields: map[string]any{"title": "Shipped", "laneStatus": "done"}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.store.Relate(data.RelateInput{From: doneLane.Ref(), Kind: data.RelClaim, To: f.pane.Ref()}, actor); err != nil {
		t.Fatal(err)
	}

	var res PaneRotateResult
	f.call(t, ToolPaneRotate, map[string]any{"pane": f.pane.ID, "harness": "codex"}, &res)

	// The stale handoff was summarized once, from the transcript.
	calls := f.runner.calls()
	if len(calls) != 1 || !strings.Contains(calls[0].Delta, "build the rotate verb") || calls[0].Harness != "claude-fable" {
		t.Fatalf("summarizer calls = %+v", calls)
	}
	wantPath := filepath.Join(f.box.Panes.Handoffs.Dir, f.pane.ID+".md")
	body, err := os.ReadFile(wantPath)
	if err != nil || !strings.Contains(string(body), "Handoff v1") {
		t.Fatalf("handoff file %s = %q, %v", wantPath, body, err)
	}
	if res.Handoff.Path != wantPath || res.Handoff.Document == nil || res.Handoff.Document.Text("filePath") != wantPath {
		t.Fatalf("handoff result = %+v", res.Handoff)
	}

	// The old pane is deprecated; the new one inherits task, lane and cwd.
	if !data.IsPaneDeprecated(res.OldPane) {
		t.Fatalf("old pane state = %q", res.OldPane.Text(data.FieldPaneState))
	}
	fresh := res.NewPane
	if fresh.ID == "" || fresh.ID == f.pane.ID || fresh.Text("harness") != "codex" || fresh.Text("cwd") != "/tmp/rotate-repo" {
		t.Fatalf("new pane = %+v", fresh)
	}
	// A pane's project is the root of its task: inheriting the task inherits
	// the project.
	ref, ok := fresh.RefField("task")
	if !ok || ref.ID != task.ID {
		t.Fatalf("new pane task = %v", ref)
	}
	if got := f.store.RootProjectID(ref.ID); got != project.ID {
		t.Fatalf("new pane project = %q, want %q", got, project.ID)
	}
	related := func(from core.Ref, kind string) []string {
		rels, err := f.store.Related(from, kind, data.Outgoing)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, rel := range rels {
			ids = append(ids, rel.To.ID)
		}
		return ids
	}
	docID := res.Handoff.Document.ID
	if got := related(fresh.Ref(), data.RelContinues); len(got) != 1 || got[0] != f.pane.ID {
		t.Fatalf("newPane --continues--> = %v, want %s", got, f.pane.ID)
	}
	if got := related(fresh.Ref(), data.RelHandoff); len(got) != 1 || got[0] != docID {
		t.Fatalf("newPane --handoff--> = %v, want %s", got, docID)
	}
	if got := related(f.pane.Ref(), data.RelHandoff); len(got) != 1 || got[0] != docID {
		t.Fatalf("oldPane --handoff--> = %v, want %s", got, docID)
	}
	if got := related(lane.Ref(), data.RelClaim); len(got) != 2 {
		t.Fatalf("lane claims = %v, want old and new pane", got)
	}
	if got := related(doneLane.Ref(), data.RelClaim); len(got) != 1 || got[0] != f.pane.ID {
		t.Fatalf("done lane claims = %v, want only the old pane %s", got, f.pane.ID)
	}

	// The new session was opened and given the handoff document path.
	if len(f.rt.opened) != 1 || f.rt.opened[0].ID != fresh.ID || f.rt.opened[0].Cwd != "/tmp/rotate-repo" {
		t.Fatalf("opened = %+v", f.rt.opened)
	}
	prompt := string(f.rt.written[fresh.ID])
	if !strings.Contains(prompt, wantPath) || !strings.Contains(prompt, f.pane.ID) || prompt != "\x1b[200~"+res.Prompt+"\x1b[201~\r" {
		t.Fatalf("continuation prompt = %q", prompt)
	}
}

func TestHandoffCadenceSummarizesOnlyTheTranscriptDelta(t *testing.T) {
	f := newHandoffFixture(t)
	h := f.box.Panes.Handoffs
	id := f.pane.ID

	// agent.handoffEveryTurns = 3: the third finished turn starts a refresh.
	if h.NoteTurn(id) || h.NoteTurn(id) {
		t.Fatal("a refresh started before the turn cadence was reached")
	}
	if !h.NoteTurn(id) {
		t.Fatal("the third turn did not start a refresh")
	}
	h.Wait()
	if n := len(f.runner.calls()); n != 1 {
		t.Fatalf("summarizer ran %d times, want 1", n)
	}

	// Inside the debounce window nothing runs, however many turns finish.
	f.appendTranscript(t, "assistant: verbs are registered\n")
	for range 6 {
		h.NoteTurn(id)
	}
	h.Wait()
	if n := len(f.runner.calls()); n != 1 {
		t.Fatalf("summarizer ran %d times inside the debounce window, want 1", n)
	}

	// After it, a budget warning refreshes at once: only the new transcript
	// goes in, with the previous handoff.
	f.now = f.now.Add(DefaultHandoffDebounce + time.Second)
	if !h.NoteBudgetWarn(id) {
		t.Fatal("budget warning did not start a refresh")
	}
	h.Wait()
	calls := f.runner.calls()
	if len(calls) != 2 {
		t.Fatalf("summarizer ran %d times, want 2", len(calls))
	}
	second := calls[1]
	if strings.Contains(second.Delta, "build the rotate verb") || !strings.Contains(second.Delta, "verbs are registered") || !strings.Contains(second.Previous, "Handoff v1") {
		t.Fatalf("second request: delta %q previous %q", second.Delta, second.Previous)
	}

	// Nothing new in the transcript: a due refresh does not call the model.
	f.now = f.now.Add(DefaultHandoffDebounce + time.Second)
	h.NoteBudgetWarn(id)
	h.Wait()
	if n := len(f.runner.calls()); n != 2 {
		t.Fatalf("summarizer ran %d times with an unchanged transcript, want 2", n)
	}
}

func TestAutoHandoffOffNeverSummarizesInTheBackground(t *testing.T) {
	f := newHandoffFixture(t)
	f.settings.Auto = false
	h := f.box.Panes.Handoffs

	for range 10 {
		if h.NoteTurn(f.pane.ID) {
			t.Fatal("a turn started a refresh with agent.autoHandoff off")
		}
	}
	if h.NoteBudgetWarn(f.pane.ID) {
		t.Fatal("a budget warning started a refresh with agent.autoHandoff off")
	}
	h.Wait()
	if n := len(f.runner.calls()); n != 0 {
		t.Fatalf("summarizer ran %d times with agent.autoHandoff off", n)
	}
	if _, has := f.store.PaneHandoffDocument(f.pane.Ref()); has {
		t.Fatal("a handoff document was created with agent.autoHandoff off")
	}
}
