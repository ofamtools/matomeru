package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
)

func TestRefinerCLIProposalRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MTM_CONFIG_DIR", dir)
	c := cli{t: t, db: filepath.Join(dir, "mtm.db")}
	source := decode[data.Record](t, c.json("task", "create", "--title", "Raw work", "--field", "readiness=raw"))
	c.stdin = fmt.Sprintf(`{"sources":[%q],"items":[{"title":"Refined work","description":"Details survive the handoff"}]}`, source.ID)
	items := decode[[]data.Record](t, c.json("refiner", "propose", "--json"))
	if len(items) != 1 || data.Readiness(items[0]) != data.ReadinessProposed || items[0].Text("description") != "Details survive the handoff" {
		t.Fatalf("proposal result: %+v", items)
	}
	tools := decode[[]mcpui.ToolSpec](t, c.json("mcp", "tools"))
	for _, name := range []string{mcpui.ToolRefinerRun, mcpui.ToolRefinerPropose, mcpui.ToolRefinerApprove, mcpui.ToolRefinerApproveQueue, mcpui.ToolRefinerLeaveRaw, mcpui.ToolRefinerDeny} {
		if !slices.ContainsFunc(tools, func(tool mcpui.ToolSpec) bool { return tool.Name == name }) {
			t.Errorf("MCP catalog is missing %s", name)
		}
	}
	c.ok("refiner", "approve", items[0].ID)
	approved := decode[data.Record](t, c.json("task", "get", items[0].ID))
	original := decode[data.Record](t, c.json("task", "get", source.ID))
	if data.Readiness(approved) != data.ReadinessRefined || !original.IsArchived() {
		t.Fatalf("approve did not refine the item and archive its source: %+v / %+v", approved, original)
	}
	c.ok("task", "restore", source.ID)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"refiner.autoAccept":true,"refiner.foldOriginals":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	items = decode[[]data.Record](t, c.json("refiner", "propose", "--json"))
	original = decode[data.Record](t, c.json("task", "get", source.ID))
	if len(items) != 1 || data.Readiness(items[0]) != data.ReadinessRefined || original.IsArchived() {
		t.Fatalf("propose ignored configured auto-accept or fold setting: %+v / %+v", items, original)
	}
}
