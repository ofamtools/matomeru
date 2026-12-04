package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/oden"
)

func runMTMCLI(t *testing.T, dbPath string, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	full := append([]string{"--db", dbPath}, args...)
	if code := run(full, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("mtm %v exited %d\nstdout: %s\nstderr: %s", args, code, stdout.String(), stderr.String())
	}
	return stdout.String()
}

func TestCLINounSetRelatedPageAndPaneSpawnNoLaunch(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mtm.db")

	// Create project task + lane via CLI.
	taskOut := runMTMCLI(t, dbPath, "task", "create", "--title", "Portal Project", "--field", "defaultDir=/tmp/portal", "--json")
	var taskRec data.Record
	if err := json.Unmarshal([]byte(taskOut), &taskRec); err != nil {
		t.Fatalf("unmarshal task: %v\n%s", err, taskOut)
	}

	laneOut := runMTMCLI(t, dbPath, "lane", "create", "--title", "Agent Lane", "--json")
	var laneRec data.Record
	if err := json.Unmarshal([]byte(laneOut), &laneRec); err != nil {
		t.Fatalf("unmarshal lane: %v\n%s", err, laneOut)
	}

	// `mtm lane set <id> task=task:<id> laneStatus=running` sets refs and fields ergonomically.
	setOut := runMTMCLI(t, dbPath, "lane", "set", laneRec.ID, "task=task:"+taskRec.ID, "laneStatus=running", "--json")
	if !strings.Contains(setOut, taskRec.ID) || !strings.Contains(setOut, `"running"`) {
		t.Fatalf("lane set output = %s", setOut)
	}

	// `mtm pane spawn --no-launch --harness claude --project <id> --lane <id>` creates pane, links project & lane claim.
	spawnOut := runMTMCLI(t, dbPath, "pane", "spawn", "--no-launch", "--harness", "claude", "--project", taskRec.ID, "--lane", laneRec.ID, "--json")
	if !strings.Contains(spawnOut, `"claude"`) || !strings.Contains(spawnOut, "/tmp/portal") || !strings.Contains(spawnOut, `"claim"`) {
		t.Fatalf("pane spawn output = %s", spawnOut)
	}

	// `mtm lane related <id>` lists the claim relation!
	relOut := runMTMCLI(t, dbPath, "lane", "related", laneRec.ID, "--rel", "claim", "--json")
	if !strings.Contains(relOut, `"claim"`) || !strings.Contains(relOut, `"pane"`) {
		t.Fatalf("lane related output = %s", relOut)
	}

	// Built-in `page` (`ui.page`) noun is now exposed directly as a CLI subcommand.
	pagesOut := runMTMCLI(t, dbPath, "page", "list", "--json")
	if !strings.Contains(pagesOut, "[") {
		t.Fatalf("page list output = %s", pagesOut)
	}
}

func TestPaneOnDonePersistentFlag(t *testing.T) {
	var params []oden.Parameter
	for _, command := range mtmPaneOpsCommands(globalOpts{}) {
		if command.Name == "spawn" {
			params = command.Parameters
		}
	}
	for _, persistent := range []bool{false, true} {
		args := []string{"--on-done-notify", "orchestrator"}
		if persistent {
			args = append(args, "--on-done-persistent")
		}
		parsed, err := oden.ParseFlags(args, params)
		if err != nil {
			t.Fatal(err)
		}
		got := paneOnDoneFromParams(parsed)
		if got == nil || got.Persistent != persistent || got.NotifyPane != "orchestrator" {
			t.Fatalf("callback = %+v, want persistent=%v", got, persistent)
		}
	}
}

// `mtm pane deprecate|undeprecate|rotate` reach the same verbs as MCP.
func TestCLIPaneDeprecateAndRotate(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mtm.db")
	var spawned struct {
		Pane data.Record `json:"pane"`
	}
	out := runMTMCLI(t, dbPath, "pane", "spawn", "--no-launch", "--harness", "claude", "--title", "Long session", "--json")
	if err := json.Unmarshal([]byte(out), &spawned); err != nil {
		t.Fatalf("unmarshal spawn: %v\n%s", err, out)
	}
	old := spawned.Pane.ID

	if out := runMTMCLI(t, dbPath, "pane", "deprecate", old, "--json"); !strings.Contains(out, `"paneState": "deprecated"`) {
		t.Fatalf("pane deprecate output = %s", out)
	}
	if out := runMTMCLI(t, dbPath, "pane", "undeprecate", old, "--json"); strings.Contains(out, `"deprecated"`) {
		t.Fatalf("pane undeprecate output = %s", out)
	}

	rotated := runMTMCLI(t, dbPath, "pane", "rotate", old, "--harness", "codex", "--no-launch", "--no-refresh", "--json")
	handoff := filepath.Join(filepath.Dir(dbPath), "files", "handoffs", old+".md")
	for _, want := range []string{`"paneState": "deprecated"`, `"codex"`, `"continues"`, handoff} {
		if !strings.Contains(rotated, want) {
			t.Fatalf("pane rotate output lacks %s:\n%s", want, rotated)
		}
	}
}
