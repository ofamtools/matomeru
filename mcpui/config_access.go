package mcpui

import (
	"encoding/json"
	"errors"
	"fmt"

	cfg "ofam.dev/matomeru/internal/config"
)

// ConfigAccessProvider is injected by the binary so MCP can inspect app-owned
// defaults without depending on the UI package.
type ConfigAccessProvider func() (*cfg.ConfigAccess, error)

func configAccessToolSpecs() []ToolSpec {
	return []ToolSpec{
		{Name: "config.defaults", Description: "Read packaged default JSON by kind (all by default). Includes every packaged config file and runtime defaults.", InputSchema: object(nil, props{"kind": text("configuration domain, or all")})},
		{Name: "config.sources", Description: "Read every configuration domain, default count, exact user override path, drop-in directory and override count.", InputSchema: object(nil, props{})},
	}
}
func (b *Toolbox) callConfigAccess(name string, raw json.RawMessage, getenv func(string) string) (any, error) {
	if b.ConfigAccess == nil {
		return nil, errors.New("config defaults provider is not configured")
	}
	access, err := b.ConfigAccess()
	if err != nil {
		return nil, err
	}
	switch name {
	case "config.defaults":
		var args struct {
			Kind string `json:"kind"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
		}
		return access.Defaults(args.Kind)
	case "config.sources":
		return access.Sources(b.configDir(getenv)), nil
	default:
		return nil, fmt.Errorf("unknown config tool %q", name)
	}
}
