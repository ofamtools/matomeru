package mcpui

import (
	"context"
	"encoding/json"
	"testing"

	cfg "ofam.dev/matomeru/internal/config"
	"ofam.dev/ochazuke/core"
)

func TestConfigAccessReadOnlyWithoutStore(t *testing.T) {
	dir := t.TempDir()
	box := &Toolbox{ConfigAccess: func() (*cfg.ConfigAccess, error) {
		return cfg.NewConfigAccess(map[string][]byte{"settings.json": []byte(`{"mouse":true}`)})
	}, Agents: &AgentProfileTools{ConfigDir: dir}, RefreshSchemas: func() error { t.Fatal("config read attempted schema refresh"); return nil }}
	for _, name := range []string{"config.defaults", "config.sources"} {
		out, err := box.Call(context.Background(), core.Actor{}, name, json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(out)
		if err != nil || !json.Valid(raw) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := box.Call(context.Background(), core.Actor{}, "config.defaults", json.RawMessage(`{"kind":"unknown"}`)); err == nil {
		t.Fatal("unknown kind accepted")
	}
}
