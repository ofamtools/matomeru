package views

import (
	"strings"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

func sampleRecordMap() data.RecordMap {
	lane := core.Ref{Kind: "lane", ID: "l1"}
	task := core.Ref{Kind: "task", ID: "t1"}
	doc := core.Ref{Kind: "document", ID: "d1"}
	other := core.Ref{Kind: "lane", ID: "l2"}
	return data.RecordMap{
		Root: lane, Depth: 2, Direction: data.MapDirBoth,
		Nodes: []data.RecordMapNode{
			{Ref: lane, Title: `My "big" [lane] (v2)` + "\nsecond line", Status: "running"},
			{Ref: doc, Title: "Spec | notes", Depth: 1},
			{Ref: other, Title: "Other", Depth: 1},
			{Ref: task, Title: "Ship <maps>", Depth: 1, Status: "open"},
		},
		Edges: []data.RecordMapEdge{
			{From: lane, Kind: "plan", To: doc, Direction: data.MapDirOut},
			{From: lane, Kind: "related", To: other, Direction: data.MapDirOut},
			{From: lane, Kind: "track", To: task, Direction: data.MapDirOut},
			{From: other, Kind: "related", To: lane, Direction: data.MapDirIn},
		},
		Truncated: true,
	}
}

func TestRecordMapMermaidEscapes(t *testing.T) {
	got := RecordMapMermaid(sampleRecordMap())
	if !strings.HasPrefix(got, "flowchart LR\n") {
		t.Fatalf("no flowchart header:\n%s", got)
	}
	for _, want := range []string{
		`n0["lane: My #quot;big#quot; #91;lane#93; (v2) second line (running)"]`,
		`n1["document: Spec #124; notes"]`,
		`n3["task: Ship #lt;maps#gt; (open)"]`,
		"n0 -->|track| n3",
		"n2 -->|related| n0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("mermaid lacks %q:\n%s", want, got)
		}
	}
	// Every label line keeps its quotes balanced: two per line.
	for _, line := range strings.Split(strings.TrimSpace(got), "\n")[1:] {
		if strings.Count(line, `"`)%2 != 0 {
			t.Errorf("unbalanced quotes: %q", line)
		}
	}
}

func TestRecordMapMarkdownAndTree(t *testing.T) {
	m := sampleRecordMap()
	md := RecordMapMarkdown(m)
	for _, want := range []string{
		"# Map: lane:l1 — My \"big\" \\[lane\\] (v2) second line",
		"```mermaid\nflowchart LR\n",
		"## Hop 1",
		"- `task:t1` **Ship \\<maps\\>** `open` — `lane:l1 --track-->`",
		"`lane:l1 <--related--`",
		"> Truncated at 4 records",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "## Hop 2") {
		t.Errorf("empty hop section:\n%s", md)
	}

	tree := RecordMapTree(m)
	for _, want := range []string{
		"lane:l1  My \"big\" [lane] (v2) second line  [running]\n",
		"├─ plan → document:d1  Spec | notes\n",
		"related ← lane:l2 " + RecordMapBackRef,
		"└─ track → task:t1  Ship <maps>  [open]\n",
		"… truncated at 4 records",
	} {
		if !strings.Contains(tree, want) {
			t.Errorf("tree lacks %q:\n%s", want, tree)
		}
	}
}
