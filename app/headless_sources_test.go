package app

import (
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/mcpui"
)

// servedTools is MCP's data tools over a memory store no TUI runs over,
// with ServeSources installed on it as the CLI and the daemon install it.
func servedTools(t *testing.T) *mcpui.DataTools {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ServeSources(store, t.TempDir())
	return mcpui.NewDataTools(store)
}

// A registry's definitions (here the bindings) list through data.query and
// filter by its text query, with no TUI running.
func TestServedDefinitionsMCP(t *testing.T) {
	tools := servedTools(t)
	all, err := tools.Query(mcpui.QueryArgs{Kind: "binding"})
	if err != nil || all.Total < 100 {
		t.Fatalf("data.query binding: %d records (%v)", all.Total, err)
	}
	some, err := tools.Query(mcpui.QueryArgs{Kind: "binding", Query: "focus.next"})
	if err != nil || some.Total == 0 || some.Total >= all.Total {
		t.Fatalf("data.query binding focus.next: %d of %d (%v)", some.Total, all.Total, err)
	}
}

// A config-file collection's record (a built-in agent profile) is found by
// data.get and listed by data.query.
func TestServedConfigFileMCP(t *testing.T) {
	tools := servedTools(t)
	rec, err := tools.Get(mcpui.GetArgs{Kind: "agent.profile", ID: "opus-implementer"})
	if err != nil || rec.Fields["source"] != "builtin" {
		t.Fatalf("data.get agent.profile opus-implementer = %+v (%v)", rec, err)
	}
	res, err := tools.Query(mcpui.QueryArgs{Kind: "agent.profile"})
	if err != nil || res.Total == 0 {
		t.Fatalf("data.query agent.profile: %d (%v)", res.Total, err)
	}
}
