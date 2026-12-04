package main

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"ofam.dev/matomeru/data"
)

func TestCLIInheritFrom(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mtm.db")
	mk := func(noun, title string) data.Record {
		var rec data.Record
		if err := json.Unmarshal([]byte(runMTMCLI(t, dbPath, noun, "create", "--title", title, "--json")), &rec); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	task, src, dst, doc := mk("task", "Proj"), mk("lane", "Src"), mk("lane", "Dst"), mk("document", "Plan")
	runMTMCLI(t, dbPath, "lane", "set", src.ID, "task=task:"+task.ID, "--json")
	runMTMCLI(t, dbPath, "lane", "relate", src.ID, "plan", "document:"+doc.ID, "--json")

	var out struct {
		Result data.InheritResult `json:"result"`
	}
	raw := runMTMCLI(t, dbPath, "lane", "inherit-from", dst.ID, "lane:"+src.ID, "--kind", "plan", "--direction", "out", "--include-refs", "--json")
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	if out.Result.Copied != 1 || len(out.Result.RefsCopied) != 1 || out.Result.RefsCopied[0] != "task" {
		t.Fatalf("inherit-from result %+v", out.Result)
	}
	// A second run is a no-op that reports the skip.
	raw = runMTMCLI(t, dbPath, "lane", "inherit-from", dst.ID, "lane:"+src.ID, "--kind", "plan", "--json")
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out.Result.Copied != 0 || out.Result.Skipped != 1 {
		t.Fatalf("second run %+v %v", out.Result, err)
	}
}
